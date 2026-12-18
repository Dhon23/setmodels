package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type appState struct {
	Version        int                         `json:"version"`
	Revision       int64                       `json:"revision"`
	Instances      []configInstance            `json:"instances"`
	ActiveID       string                      `json:"activeId,omitempty"`
	PreviewViews   map[string]string           `json:"previewViews,omitempty"`
	ActiveProvider string                      `json:"activeProvider,omitempty"`
	Sessions       map[string]*providerSession `json:"sessions,omitempty"`

	Provider providerState   `json:"provider,omitempty"`
	Fetch    fetchCacheState `json:"fetch,omitempty"`
}

const stateVersion = 2

type configInstance struct {
	ID    string `json:"id"`
	Tool  string `json:"tool"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Slug  string `json:"slug"`
}

type providerState struct {
	Preset string `json:"preset,omitempty"`
	Base   string `json:"base,omitempty"`
	Path   string `json:"path,omitempty"`
	EnvVar string `json:"envVar,omitempty"`
}

type fetchCacheState struct {
	Models    []modelInfo `json:"models,omitempty"`
	Checked   []string    `json:"checked,omitempty"`
	Search    string      `json:"search,omitempty"`
	FetchedAt string      `json:"fetchedAt,omitempty"`
}

type providerSession struct {
	Preset  string      `json:"preset,omitempty"`
	Slug    string      `json:"slug,omitempty"`
	Base    string      `json:"base,omitempty"`
	Path    string      `json:"path,omitempty"`
	EnvVar  string      `json:"envVar,omitempty"`
	Models  []modelInfo `json:"models,omitempty"`
	Checked []string    `json:"checked,omitempty"`
	Search  string      `json:"search,omitempty"`

	SortMode string `json:"sortMode,omitempty"`

	ApplyAllTabs bool   `json:"applyAllTabs,omitempty"`
	FetchedAt    string `json:"fetchedAt,omitempty"`

	ActiveInstanceID string `json:"activeInstanceId,omitempty"`
}

func presetSlug(presetName string) string {
	switch strings.TrimSpace(presetName) {
	case "Kenari":
		return "kenari-id"
	case "OpenRouter":
		return "openrouter"
	case "OpenAI":
		return "openai"
	case "Groq":
		return "groq"
	case "Ollama (local)":
		return "ollama"
	case "LM Studio (local)":
		return "lm-studio"
	}
	return ""
}

func defaultSession(presetName string) *providerSession {
	s := &providerSession{Preset: presetName, Slug: presetSlug(presetName)}
	for _, p := range presetList() {
		if p.Name == presetName {
			s.Base, s.Path, s.EnvVar = p.Base, p.Path, p.EnvVar
			break
		}
	}
	if s.Path == "" {
		s.Path = "/v1/models"
	}
	return s
}

func (st appState) ActiveSession() *providerSession {
	if st.Sessions == nil {
		return nil
	}
	return st.Sessions[st.ActiveProvider]
}

func (st appState) SessionFor(presetName string) *providerSession {
	if st.Sessions == nil {
		return nil
	}
	return st.Sessions[presetName]
}

func (st *appState) EnsureSession(presetName string) *providerSession {
	if st.Sessions == nil {
		st.Sessions = map[string]*providerSession{}
	}
	if s := st.Sessions[presetName]; s != nil {
		return s
	}
	s := defaultSession(presetName)
	st.Sessions[presetName] = s
	return s
}

func MatchingInstances(insts []configInstance, slug string) []configInstance {
	var out []configInstance
	for _, inst := range insts {
		if slugEq(inst.Slug, slug) {
			out = append(out, inst)
		}
	}
	return out
}

// slugEq compares provider IDs case-insensitively, ignoring surrounding
// whitespace. A config tab is visible only in the session whose Provider ID
// matches its slug, so `Kenari-ID` vs `kenari-id` must not hide the tab.
func slugEq(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

func canonicalSlug(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func ApplyTargets(insts []configInstance, s *providerSession) []configInstance {
	if s == nil || s.Slug == "" {
		return nil
	}
	if s.ApplyAllTabs {
		return MatchingInstances(insts, s.Slug)
	}
	for _, inst := range insts {
		if inst.ID == s.ActiveInstanceID && slugEq(inst.Slug, s.Slug) {
			return []configInstance{inst}
		}
	}
	return nil
}

func sessionActiveInstance(insts []configInstance, s *providerSession) string {
	matches := MatchingInstances(insts, s.Slug)
	for _, inst := range matches {
		if inst.ID == s.ActiveInstanceID {
			return inst.ID
		}
	}
	if len(matches) > 0 {
		return matches[0].ID
	}
	return ""
}

func normalizeSessionTabs(st *appState) {
	for _, s := range st.Sessions {
		if s != nil {
			s.ActiveInstanceID = sessionActiveInstance(st.Instances, s)
		}
	}
}

func normalizeSession(s *providerSession) {
	s.Preset = strings.TrimSpace(s.Preset)
	s.Slug = canonicalSlug(s.Slug)
	s.Base = strings.TrimSpace(s.Base)
	s.Path = strings.TrimSpace(s.Path)
	s.EnvVar = strings.TrimSpace(s.EnvVar)
	s.SortMode = normalizeSortMode(s.SortMode)
	s.ActiveInstanceID = strings.TrimSpace(s.ActiveInstanceID)
	s.FetchedAt = strings.TrimSpace(s.FetchedAt)
	models := s.Models[:0]
	for _, m := range s.Models {
		m.ID = strings.TrimSpace(m.ID)
		if m.ID == "" {
			continue
		}
		models = append(models, m)
	}
	s.Models = models
	seen := map[string]bool{}
	checked := s.Checked[:0]
	for _, id := range s.Checked {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		checked = append(checked, id)
	}
	s.Checked = checked
}

type stateStore struct {
	mu    sync.Mutex
	path  string
	state appState
}

var defaultStore *stateStore

func stateFilePath() (string, error) {
	if p := strings.TrimSpace(os.Getenv("SETMODELS_STATE")); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "setmodels", "state.json"), nil
}

var errRevisionConflict = fmt.Errorf("revision conflict")

func newInstanceID() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err == nil {
		return "cfg-" + hex.EncodeToString(b[:])
	}
	return fmt.Sprintf("cfg-%d", time.Now().UnixNano())
}

func defaultAppState() appState {
	st := appState{Version: stateVersion, PreviewViews: map[string]string{}}
	for _, t := range targets {
		st.Instances = append(st.Instances, configInstance{
			ID:    newInstanceID(),
			Tool:  t.Tool(),
			Label: t.Tool(),
			Path:  t.DefaultPath(),
			Slug:  "kenari-id",
		})
	}
	if len(st.Instances) > 0 {
		st.ActiveID = st.Instances[0].ID
	}
	st.ActiveProvider = "Kenari"
	st.Sessions = map[string]*providerSession{"Kenari": defaultSession("Kenari")}
	return st
}

func (s *stateStore) backfillDatesAsync() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), modelsDevTimeout+5*time.Second)
		defer cancel()
		var work appState
		var rev int64
		s.mu.Lock()
		work = cloneAppState(s.state)
		rev = work.Revision
		s.mu.Unlock()
		n := backfillSessionDates(ctx, &work, defaultModelsDev)
		if n == 0 {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.state.Revision != rev {
			return
		}
		s.state = work
		if err := s.writeStateLocked(); err != nil {
			slog.Warn("backfill persist", "err", err)
		}
	}()
}

func quarantineCorruptState(path string, data []byte) {
	quarantine := path + ".corrupt-" + time.Now().Format("20060102-150405")
	if err := os.WriteFile(quarantine, data, 0o600); err != nil {
		slog.Warn("quarantine corrupt state", "err", err)
		return
	}
	slog.Warn("quarantined corrupt state file", "from", path, "to", quarantine)
}

func newStateStore(path string) (*stateStore, error) {
	s := &stateStore{path: path}
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		var st appState
		if jerr := json.Unmarshal(data, &st); jerr != nil {
			quarantineCorruptState(path, data)
			s.state = defaultAppState()
			return s, fmt.Errorf("parse %s: %w", path, jerr)
		}
		st, nerr := normalizeAppState(st)
		if nerr != nil {
			quarantineCorruptState(path, data)
			s.state = defaultAppState()
			return s, fmt.Errorf("validate %s: %w", path, nerr)
		}
		s.state = st
		s.backfillDatesAsync()
		return s, nil
	case errors.Is(err, fs.ErrNotExist):
		s.state = defaultAppState()
		if werr := s.writeStateLocked(); werr != nil {
			return s, fmt.Errorf("write seed state: %w", werr)
		}
		return s, nil
	default:
		s.state = defaultAppState()
		return s, fmt.Errorf("read %s: %w", path, err)
	}
}

func (s *stateStore) Snapshot() appState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneAppState(s.state)
}

func (s *stateStore) Replace(next appState) (appState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean, err := normalizeAppState(next)
	if err != nil {
		return appState{}, err
	}
	if clean.Revision != s.state.Revision {
		return appState{}, fmt.Errorf("%w: base %d, current %d", errRevisionConflict, clean.Revision, s.state.Revision)
	}
	clean.Revision = s.state.Revision + 1
	prev := s.state
	s.state = clean
	if err := s.writeStateLocked(); err != nil {
		s.state = prev
		return appState{}, err
	}
	return cloneAppState(s.state), nil
}

func (s *stateStore) writeStateLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return atomicWrite(s.path, data)
}

func cloneAppState(st appState) appState {
	data, err := json.Marshal(st)
	if err != nil {
		slog.Error("clone app state", "err", err)
		return st
	}
	var out appState
	if err := json.Unmarshal(data, &out); err != nil {
		slog.Error("clone app state", "err", err)
		return st
	}
	return out
}

func normalizeAppState(in appState) (appState, error) {
	if in.Version > stateVersion {
		return appState{}, fmt.Errorf("unsupported state version %d", in.Version)
	}
	out := in
	out.Version = stateVersion
	out.Instances = []configInstance{}
	seen := map[string]bool{}
	for _, inst := range in.Instances {
		inst.ID = strings.TrimSpace(inst.ID)
		inst.Tool = strings.TrimSpace(inst.Tool)
		inst.Label = strings.TrimSpace(inst.Label)
		inst.Path = strings.TrimSpace(inst.Path)
		inst.Slug = canonicalSlug(inst.Slug)
		t, err := findTarget(inst.Tool)
		if err != nil {
			return appState{}, fmt.Errorf("instance %q: %w", inst.ID, err)
		}
		if inst.Label == "" {
			inst.Label = inst.Tool
		}
		if inst.Path == "" {
			inst.Path = t.DefaultPath()
		}
		if inst.Slug == "" {
			inst.Slug = "kenari-id"
		}
		if inst.ID == "" {
			inst.ID = newInstanceID()
		}
		if seen[inst.ID] {
			return appState{}, fmt.Errorf("duplicate instance id %q", inst.ID)
		}
		seen[inst.ID] = true
		out.Instances = append(out.Instances, inst)
	}
	out.ActiveID = strings.TrimSpace(in.ActiveID)
	if !seen[out.ActiveID] {
		if len(out.Instances) > 0 {
			out.ActiveID = out.Instances[0].ID
		} else {
			out.ActiveID = ""
		}
	}
	out.PreviewViews = map[string]string{}
	for id, v := range in.PreviewViews {
		if !seen[id] {
			continue
		}
		if v == "formatted" {
			out.PreviewViews[id] = "formatted"
		} else {
			out.PreviewViews[id] = "raw"
		}
	}

	out.Sessions = map[string]*providerSession{}
	for key, s := range in.Sessions {
		if s == nil {
			s = &providerSession{}
		}
		normalizeSession(s)
		if s.Preset == "" {
			s.Preset = strings.TrimSpace(key)
		}
		if s.Slug == "" {
			s.Slug = presetSlug(s.Preset)
		}
		out.Sessions[key] = s
	}
	out.ActiveProvider = strings.TrimSpace(in.ActiveProvider)
	if out.ActiveProvider == "" && len(in.Sessions) == 0 {
		preset := strings.TrimSpace(in.Provider.Preset)
		if preset == "" {
			preset = "Kenari"
		}
		s := &providerSession{
			Preset:    preset,
			Slug:      presetSlug(preset),
			Base:      strings.TrimSpace(in.Provider.Base),
			Path:      strings.TrimSpace(in.Provider.Path),
			EnvVar:    strings.TrimSpace(in.Provider.EnvVar),
			Search:    in.Fetch.Search,
			FetchedAt: strings.TrimSpace(in.Fetch.FetchedAt),
			Models:    in.Fetch.Models,
			Checked:   in.Fetch.Checked,
		}
		normalizeSession(s)

		d := defaultSession(preset)
		if s.Base == "" {
			s.Base = d.Base
		}
		if s.Path == "" {
			s.Path = d.Path
		}
		if s.EnvVar == "" {
			s.EnvVar = d.EnvVar
		}
		out.Sessions[preset] = s
		out.ActiveProvider = preset
	}
	if out.ActiveProvider == "" {

		out.ActiveProvider = firstSessionKey(out.Sessions)
	}
	if _, ok := out.Sessions[out.ActiveProvider]; !ok && out.ActiveProvider != "" {

		if k := firstSessionKey(out.Sessions); k != "" {
			out.ActiveProvider = k
		} else {
			out.Sessions[out.ActiveProvider] = defaultSession(out.ActiveProvider)
		}
	}
	if len(out.Sessions) == 0 {
		s := defaultSession("Kenari")
		out.Sessions["Kenari"] = s
		out.ActiveProvider = "Kenari"
	}

	out.Provider = providerState{}
	out.Fetch = fetchCacheState{}

	if ks := out.SessionFor("Kenari"); ks != nil && ks.ActiveInstanceID == "" {
		ks.ActiveInstanceID = out.ActiveID
	}
	normalizeSessionTabs(&out)

	if sess := out.ActiveSession(); sess != nil && sess.ActiveInstanceID != "" {
		out.ActiveID = sess.ActiveInstanceID
	}
	return out, nil
}

func firstSessionKey(m map[string]*providerSession) string {
	best := ""
	for k := range m {
		if best == "" || k < best {
			best = k
		}
	}
	return best
}

func marshalState(st appState) ([]byte, error) {
	return json.Marshal(st)
}

func unmarshalState(data []byte) (appState, error) {
	var st appState
	err := json.Unmarshal(data, &st)
	return st, err
}

func handleStateGet(w http.ResponseWriter, r *http.Request) {
	if defaultStore == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "state store unavailable"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, defaultStore.Snapshot())
}

func handleStatePut(w http.ResponseWriter, r *http.Request) {
	if defaultStore == nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "state store unavailable"})
		return
	}
	var st appState
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&st); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid request body"})
		return
	}
	saved, err := defaultStore.Replace(st)
	if err != nil {
		if errors.Is(err, errRevisionConflict) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, saved)
}
