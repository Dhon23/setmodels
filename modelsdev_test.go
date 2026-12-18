package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func stubCatalogJSON() ([]byte, *httptest.Server) {
	body := []byte(`{
		"kenari": {"name": "Kenari", "models": {
			"base-model": {"release_date": "2024-01-15", "canonical_model_id": "acme/base-model"},
			"new-model": {"release_date": "2026-06-01"}
		}},
		"openrouter": {"name": "OpenRouter", "models": {
			"acme/base-model": {"release_date": "2024-02-01"},
			"acme/new-model:free": {"release_date": "2026-01-01"}
		}}
	}`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	return body, srv
}

func TestStripVariantSuffixes(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"m1":                        "m1",
		"m1:free":                   "m1",
		"m1:batch":                  "m1",
		"m1-abliterated":            "m1",
		"m1-abliterated:free":       "m1",
		"m1:free:batch":             "m1",
		"vendor/m1:free":            "vendor/m1",
		"free":                      "free",
		":free":                     ":free",
		"m1-free":                   "m1-free",
		"abliterated":               "abliterated",
		"x-abliterated-abliterated": "x",
	}
	for in, want := range cases {
		if got := stripVariantSuffixes(in); got != want {
			t.Errorf("stripVariantSuffixes(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestModelsDevProviderID(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"Kenari": "kenari", "OpenRouter": "openrouter", "OpenAI": "openai",
		"Groq": "groq", "LM Studio (local)": "lmstudio",
		"Ollama (local)": "", "Custom": "", "": "",
	}
	for preset, id := range want {
		if got := modelsDevProviderID(preset); got != id {
			t.Errorf("modelsDevProviderID(%q) = %q, want %q", preset, got, id)
		}
	}
}

func TestReleaseDateLookupChain(t *testing.T) {
	t.Parallel()
	_, srv := stubCatalogJSON()
	defer srv.Close()
	c := &modelsDevClient{url: srv.URL}
	if !c.ensureLoaded(context.Background()) {
		t.Fatal("ensureLoaded failed against stub catalog")
	}
	cases := []struct{ prov, id, want string }{
		{"kenari", "base-model", "2024-01-15"},
		{"kenari", "base-model:free", "2024-01-15"},
		{"kenari", "new-model-abliterated", "2026-06-01"},
		{"kenari", "acme/base-model", "2024-01-15"},
		{"kenari", "acme/base-model:batch", "2024-01-15"},
		{"openrouter", "acme/base-model", "2024-02-01"},
		{"openrouter", "acme/new-model:batch", ""},
		{"kenari", "unknown-model", ""},
		{"nope", "base-model", ""},
	}
	for _, tc := range cases {
		if got := c.releaseDateFor(tc.prov, tc.id); got != tc.want {
			t.Errorf("releaseDateFor(%q, %q) = %q, want %q", tc.prov, tc.id, got, tc.want)
		}
	}
}

func TestStampReleaseDates(t *testing.T) {
	t.Parallel()
	_, srv := stubCatalogJSON()
	defer srv.Close()
	c := &modelsDevClient{url: srv.URL}
	models := []modelInfo{{ID: "base-model:free"}, {ID: "unknown"}, {ID: "new-model"}}
	stampReleaseDates(context.Background(), "Kenari", models, c)
	if models[0].ReleaseDate != "2024-01-15" || models[1].ReleaseDate != "" || models[2].ReleaseDate != "2026-06-01" {
		t.Errorf("stamped = %+v", models)
	}

	models = []modelInfo{{ID: "base-model"}}
	stampReleaseDates(context.Background(), "Custom", models, c)
	if models[0].ReleaseDate != "" {
		t.Errorf("custom preset stamped unexpectedly: %+v", models[0])
	}
}

func TestModelsDevClientCacheAndStale(t *testing.T) {
	_, srv := stubCatalogJSON()
	defer srv.Close()
	calls := 0
	broken := false
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if broken {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, `{"kenari":{"models":{"m":{"release_date":"2025-01-01"}}}}`)
	}))
	defer srv2.Close()
	c := &modelsDevClient{url: srv2.URL}

	if !c.ensureLoaded(context.Background()) {
		t.Fatal("first load failed")
	}

	if !c.ensureLoaded(context.Background()) || calls != 1 {
		t.Fatalf("cache not honored: calls=%d", calls)
	}

	c.mu.Lock()
	c.fetchedAt = time.Now().Add(-2 * modelsDevTTL)
	c.mu.Unlock()
	broken = true
	if !c.ensureLoaded(context.Background()) {
		t.Fatal("stale catalog not served after failed refresh")
	}
	if got := c.releaseDateFor("kenari", "m"); got != "2025-01-01" {
		t.Errorf("stale lookup = %q, want 2025-01-01", got)
	}

	c2 := &modelsDevClient{url: srv2.URL}
	if c2.ensureLoaded(context.Background()) {
		t.Error("ensureLoaded succeeded with broken catalog and no cache")
	}
	if got := c2.releaseDateFor("kenari", "m"); got != "" {
		t.Errorf("lookup without catalog = %q, want empty", got)
	}
}

func TestSortModes(t *testing.T) {
	t.Parallel()
	models := []modelInfo{
		{ID: "b-2024", ReleaseDate: "2024-05-01"},
		{ID: "a-undated"},
		{ID: "d-2026", ReleaseDate: "2026-01-01"},
		{ID: "c-2024", ReleaseDate: "2024-05-01"},
	}
	ids := func(mode string) string {
		cp := append([]modelInfo(nil), models...)
		sortModelsBy(cp, mode)
		out := make([]string, len(cp))
		for i, m := range cp {
			out[i] = m.ID
		}
		return strings.Join(out, ",")
	}
	if got, want := ids(sortByName), "a-undated,b-2024,c-2024,d-2026"; got != want {
		t.Errorf("name order = %s, want %s", got, want)
	}
	if got, want := ids(sortByNewest), "d-2026,b-2024,c-2024,a-undated"; got != want {
		t.Errorf("newest order = %s, want %s (undated last)", got, want)
	}
	if got, want := ids(sortByOldest), "b-2024,c-2024,d-2026,a-undated"; got != want {
		t.Errorf("oldest order = %s, want %s (undated last)", got, want)
	}
	if got := normalizeSortMode("bogus"); got != sortByName {
		t.Errorf("normalizeSortMode(bogus) = %q, want name", got)
	}
	if got := cycleSortMode(sortByName); got != sortByNewest {
		t.Errorf("cycle(name) = %q, want newest", got)
	}
	if got := cycleSortMode(sortByNewest); got != sortByOldest {
		t.Errorf("cycle(newest) = %q, want oldest", got)
	}
	if got := cycleSortMode(sortByOldest); got != sortByName {
		t.Errorf("cycle(oldest) = %q, want name", got)
	}
	if got := cycleSortMode("bogus"); got != sortByNewest {
		t.Errorf("cycle(bogus) = %q, want newest (normalize first)", got)
	}
}
