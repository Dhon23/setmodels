package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

const modelsDevURL = "https://models.dev/api.json"
const modelsDevTTL = 24 * time.Hour
const modelsDevTimeout = 15 * time.Second
const modelsDevMaxBytes = 32 << 20

func modelsDevProviderID(presetName string) string {
	switch strings.TrimSpace(presetName) {
	case "Kenari":
		return "kenari"
	case "OpenRouter":
		return "openrouter"
	case "OpenAI":
		return "openai"
	case "Groq":
		return "groq"
	case "LM Studio (local)":
		return "lmstudio"
	}
	return ""
}

type catalogEntry struct {
	ReleaseDate      string `json:"release_date"`
	CanonicalModelID string `json:"canonical_model_id"`
}

type modelsDevClient struct {
	mu        sync.Mutex
	byProv    map[string]map[string]catalogEntry
	byCanon   map[string]map[string]string
	fetchedAt time.Time
	isLoaded  bool
	url       string
}

var defaultModelsDev = &modelsDevClient{url: modelsDevURL}

var fetchModelsDev = func(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("models.dev returned HTTP %d %s", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	return io.ReadAll(io.LimitReader(resp.Body, modelsDevMaxBytes))
}

func (c *modelsDevClient) ensureLoaded(ctx context.Context) bool {
	c.mu.Lock()
	if c.isLoaded && time.Since(c.fetchedAt) < modelsDevTTL {
		c.mu.Unlock()
		return true
	}
	c.mu.Unlock()

	fctx, cancel := context.WithTimeout(ctx, modelsDevTimeout)
	defer cancel()
	body, err := fetchModelsDev(fctx, c.url)
	if err != nil {
		c.mu.Lock()
		isLoaded := c.isLoaded
		c.mu.Unlock()
		return isLoaded
	}
	var raw map[string]struct {
		Models map[string]catalogEntry `json:"models"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		c.mu.Lock()
		isLoaded := c.isLoaded
		c.mu.Unlock()
		return isLoaded
	}
	byProv := make(map[string]map[string]catalogEntry, len(raw))
	byCanon := make(map[string]map[string]string, len(raw))
	for prov, p := range raw {
		if len(p.Models) == 0 {
			continue
		}
		byProv[prov] = p.Models
		reverse := map[string]string{}
		for id, e := range p.Models {
			if e.CanonicalModelID != "" {
				if _, taken := reverse[e.CanonicalModelID]; !taken {
					reverse[e.CanonicalModelID] = id
				}
			}
		}
		byCanon[prov] = reverse
	}
	c.mu.Lock()
	c.byProv, c.byCanon, c.fetchedAt, c.isLoaded = byProv, byCanon, time.Now(), true
	c.mu.Unlock()
	return true
}

func stripVariantSuffixes(id string) string {
	for {
		trimmed := id
		for _, suf := range []string{":free", ":batch", "-abliterated"} {
			if strings.HasSuffix(trimmed, suf) && len(trimmed) > len(suf) {
				trimmed = strings.TrimSuffix(trimmed, suf)
				break
			}
		}
		if trimmed == id {
			return id
		}
		id = trimmed
	}
}

func (c *modelsDevClient) releaseDateFor(provID, modelID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.isLoaded {
		return ""
	}
	models := c.byProv[provID]
	if models == nil {
		return ""
	}
	if e, ok := models[modelID]; ok && e.ReleaseDate != "" {
		return e.ReleaseDate
	}
	if stripped := stripVariantSuffixes(modelID); stripped != modelID {
		if e, ok := models[stripped]; ok && e.ReleaseDate != "" {
			return e.ReleaseDate
		}
	}
	canon := c.byCanon[provID]
	for _, key := range []string{modelID, stripVariantSuffixes(modelID)} {
		if id, ok := canon[key]; ok {
			if e, ok := models[id]; ok && e.ReleaseDate != "" {
				return e.ReleaseDate
			}
		}
	}
	return ""
}

func stampReleaseDates(ctx context.Context, presetName string, models []modelInfo, client *modelsDevClient) int {
	provID := modelsDevProviderID(presetName)
	if provID == "" || client == nil {
		return 0
	}
	if !client.ensureLoaded(ctx) {
		return 0
	}
	n := 0
	for i := range models {
		if models[i].ReleaseDate != "" {
			continue
		}
		if d := client.releaseDateFor(provID, models[i].ID); d != "" {
			models[i].ReleaseDate = d
			n++
		}
	}
	return n
}

func backfillSessionDates(ctx context.Context, st *appState, client *modelsDevClient) int {
	if client == nil {
		return 0
	}

	needs := false
	for _, s := range st.Sessions {
		if s == nil || modelsDevProviderID(s.Preset) == "" {
			continue
		}
		for _, m := range s.Models {
			if m.ReleaseDate == "" {
				needs = true
				break
			}
		}
		if needs {
			break
		}
	}
	if !needs || !client.ensureLoaded(ctx) {
		return 0
	}
	total := 0
	for _, s := range st.Sessions {
		if s == nil {
			continue
		}
		total += stampReleaseDates(ctx, s.Preset, s.Models, client)
	}
	return total
}

const (
	sortByName   = "name"
	sortByNewest = "newest"
	sortByOldest = "oldest"
)

func normalizeSortMode(s string) string {
	switch strings.TrimSpace(s) {
	case sortByNewest, sortByOldest:
		return strings.TrimSpace(s)
	}
	return sortByName
}

func cycleSortMode(s string) string {
	switch normalizeSortMode(s) {
	case sortByName:
		return sortByNewest
	case sortByNewest:
		return sortByOldest
	}
	return sortByName
}

func sortLabel(mode string) string {
	switch normalizeSortMode(mode) {
	case sortByNewest:
		return "newest"
	case sortByOldest:
		return "oldest"
	}
	return "name"
}

func lessBySortMode(mode string, a, b modelInfo) bool {
	switch normalizeSortMode(mode) {
	case sortByNewest, sortByOldest:
		ad, bd := strings.TrimSpace(a.ReleaseDate), strings.TrimSpace(b.ReleaseDate)
		if (ad == "") != (bd == "") {
			return ad != ""
		}
		if ad != bd {
			if normalizeSortMode(mode) == sortByNewest {
				return ad > bd
			}
			return ad < bd
		}
	}
	return a.ID < b.ID
}

func sortModelsBy(models []modelInfo, mode string) {
	sort.SliceStable(models, func(i, j int) bool {
		return lessBySortMode(mode, models[i], models[j])
	})
}
