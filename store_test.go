package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStateStoreSeedAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "state.json")
	s, err := newStateStore(path)
	if err != nil {
		t.Fatalf("newStateStore: %v", err)
	}
	snap := s.Snapshot()
	if len(snap.Instances) != 3 {
		t.Fatalf("seeded %d instances, want 3 (one per target)", len(snap.Instances))
	}
	wantTools := []string{"goose", "dsh", "opencode"}
	for i, want := range wantTools {
		if snap.Instances[i].Tool != want {
			t.Errorf("instance %d tool = %q, want %q", i, snap.Instances[i].Tool, want)
		}
		if snap.Instances[i].Path == "" || snap.Instances[i].Slug != "kenari-id" {
			t.Errorf("instance %d = %+v, want path + slug kenari-id", i, snap.Instances[i])
		}
	}
	if snap.ActiveID != snap.Instances[0].ID {
		t.Errorf("active = %q, want first instance %q", snap.ActiveID, snap.Instances[0].ID)
	}
	if sess := snap.ActiveSession(); sess == nil || sess.Preset != "Kenari" || sess.Slug != "kenari-id" || sess.EnvVar == "" {
		t.Errorf("session seed = %+v, want active Kenari session, slug kenari-id, prefilled", sess)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("seed state file not written: %v", err)
	}

	snap.Instances[0].Label = "mine"

	groq := snap.EnsureSession("Groq")
	groq.Models = []modelInfo{{ID: "gpt-x"}}
	groq.Checked = []string{"gpt-x", "gpt-x", " "}
	snap.ActiveProvider = "Groq"
	snap.PreviewViews = map[string]string{snap.Instances[0].ID: "formatted", "ghost": "formatted"}
	saved, err := s.Replace(snap)
	if err != nil {
		t.Fatalf("Replace: %v", err)
	}
	if saved.Revision != 1 {
		t.Errorf("revision = %d, want 1", saved.Revision)
	}
	if got := saved.SessionFor("Groq").Checked; len(got) != 1 || got[0] != "gpt-x" {
		t.Errorf("groq checked = %v, want deduped [gpt-x]", got)
	}
	if got := saved.SessionFor("Kenari"); got == nil || len(got.Models) != 0 {
		t.Errorf("kenari session = %+v, want present and empty (sessions are independent)", got)
	}
	if _, ok := saved.PreviewViews["ghost"]; ok {
		t.Errorf("previewViews kept unknown instance id: %v", saved.PreviewViews)
	}

	s2, err := newStateStore(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	snap2 := s2.Snapshot()
	if snap2.Revision != 1 || snap2.Instances[0].Label != "mine" || snap2.ActiveProvider != "Groq" {
		t.Errorf("reloaded = rev %d label %q active %q, want 1/mine/Groq",
			snap2.Revision, snap2.Instances[0].Label, snap2.ActiveProvider)
	}

	bad := snap2
	bad.Instances[0].Tool = "nope"
	if _, err := s2.Replace(bad); err == nil {
		t.Fatal("Replace with unknown tool succeeded, want error")
	}
	if got := s2.Snapshot(); got.Revision != 1 || got.Instances[0].Tool != "goose" {
		t.Errorf("store changed after rejected Replace: rev %d tool %q", got.Revision, got.Instances[0].Tool)
	}

	stale := s2.Snapshot()
	stale.ActiveID = "missing"
	saved3, err := s2.Replace(stale)
	if err != nil {
		t.Fatalf("Replace stale active: %v", err)
	}
	if saved3.ActiveID != saved3.Instances[0].ID {
		t.Errorf("active = %q, want first instance %q", saved3.ActiveID, saved3.Instances[0].ID)
	}

	if err := os.WriteFile(path, []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	s3, err := newStateStore(path)
	if err == nil {
		t.Fatal("corrupt state file: newStateStore succeeded, want error")
	}
	if len(s3.Snapshot().Instances) != 3 {
		t.Errorf("corrupt fallback instances = %d, want seeded 3", len(s3.Snapshot().Instances))
	}
}

func TestLegacyV1Migration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	v1 := map[string]any{
		"version":  1,
		"revision": 7,
		"instances": []map[string]any{
			{"id": "i1", "tool": "goose", "label": "goose", "path": "~/.config/goose/custom_providers/<id>.json", "slug": "kenari-id"},
		},
		"activeId": "i1",
		"provider": map[string]any{"preset": "Kenari", "base": "https://kenari.id/v1", "path": "/models", "envVar": "KENARI_ID_API_KEY"},
		"fetch": map[string]any{
			"models":  []map[string]any{{"id": "m1"}, {"id": "m2"}},
			"checked": []string{"m1"}, "search": "m", "fetchedAt": "2026-01-01T00:00:00Z",
		},
	}
	data, err := json.Marshal(v1)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := newStateStore(path)
	if err != nil {
		t.Fatalf("newStateStore v1: %v", err)
	}
	snap := s.Snapshot()
	if snap.Version != stateVersion {
		t.Errorf("version = %d, want %d", snap.Version, stateVersion)
	}
	if snap.ActiveProvider != "Kenari" {
		t.Errorf("activeProvider = %q, want Kenari", snap.ActiveProvider)
	}
	sess := snap.SessionFor("Kenari")
	if sess == nil {
		t.Fatal("no Kenari session after migration")
	}
	if sess.Slug != "kenari-id" || sess.Base != "https://kenari.id/v1" || sess.EnvVar != "KENARI_ID_API_KEY" {
		t.Errorf("migrated session form = %+v", sess)
	}
	if len(sess.Models) != 2 || len(sess.Checked) != 1 || sess.Checked[0] != "m1" || sess.Search != "m" {
		t.Errorf("migrated session cache = models %v checked %v search %q", sess.Models, sess.Checked, sess.Search)
	}
	if len(snap.Instances) != 1 || snap.Instances[0].Slug != "kenari-id" {
		t.Errorf("instances after migration = %+v", snap.Instances)
	}

	v1["provider"] = map[string]any{}
	data, _ = json.Marshal(v1)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	s2, err := newStateStore(path)
	if err != nil {
		t.Fatalf("newStateStore v1 no preset: %v", err)
	}
	if got := s2.Snapshot().ActiveProvider; got != "Kenari" {
		t.Errorf("activeProvider (no preset) = %q, want Kenari", got)
	}
}

func TestSlugEqCaseAndSpaceInsensitive(t *testing.T) {
	t.Parallel()
	pairs := [][2]string{
		{"kenari-id", "kenari-id"},
		{"Kenari-ID", "kenari-id"},
		{" kenari-id ", "kenari-id"},
		{"KENARI-ID ", " kenari-id"},
		{"", ""},
	}
	for _, p := range pairs {
		if !slugEq(p[0], p[1]) {
			t.Errorf("slugEq(%q, %q) = false, want true", p[0], p[1])
		}
	}
	for _, p := range [][2]string{{"kenari-id", "openrouter"}, {"kenari-id", ""}, {"groq", "openai"}} {
		if slugEq(p[0], p[1]) {
			t.Errorf("slugEq(%q, %q) = true, want false", p[0], p[1])
		}
	}
}

func TestMatchingInstancesCaseInsensitiveSlug(t *testing.T) {
	t.Parallel()
	insts := []configInstance{
		{ID: "a", Tool: "goose", Slug: "Kenari-ID"},
		{ID: "b", Tool: "goose", Slug: "openrouter"},
		{ID: "c", Tool: "dsh", Slug: " kenari-id "},
	}
	got := MatchingInstances(insts, "kenari-id")
	if len(got) != 2 || got[0].ID != "a" || got[1].ID != "c" {
		t.Errorf("MatchingInstances(kenari-id) = %+v, want [a c] (case/space-insensitive)", got)
	}
	if got := MatchingInstances(insts, " KENARI-ID"); len(got) != 2 {
		t.Errorf("MatchingInstances(' KENARI-ID') = %+v, want 2", got)
	}
}

func TestNormalizeCanonicalizesSlugCase(t *testing.T) {
	t.Parallel()
	st := appState{
		Version: stateVersion,
		Instances: []configInstance{
			{ID: "a", Tool: "goose", Slug: "Kenari-ID"},
			{ID: "b", Tool: "dsh", Slug: "OPENROUTER"},
		},
		ActiveID: "a", ActiveProvider: "Kenari",
		Sessions: map[string]*providerSession{
			"Kenari": {Preset: "Kenari", Slug: " Kenari-ID ", ActiveInstanceID: "a"},
		},
	}
	out, err := normalizeAppState(st)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if out.Instances[0].Slug != "kenari-id" || out.Instances[1].Slug != "openrouter" {
		t.Errorf("normalized slugs = %q, %q, want kenari-id, openrouter", out.Instances[0].Slug, out.Instances[1].Slug)
	}
	if got := out.SessionFor("Kenari").Slug; got != "kenari-id" {
		t.Errorf("normalized session slug = %q, want kenari-id", got)
	}
}

func TestPresetSlugAndMatchingInstances(t *testing.T) {
	t.Parallel()
	want := map[string]string{
		"Kenari": "kenari-id", "OpenRouter": "openrouter", "OpenAI": "openai",
		"Groq": "groq", "Ollama (local)": "ollama", "LM Studio (local)": "lm-studio",
		"Custom": "",
	}
	for preset, slug := range want {
		if got := presetSlug(preset); got != slug {
			t.Errorf("presetSlug(%q) = %q, want %q", preset, got, slug)
		}
		if s := defaultSession(preset); s.Slug != slug || len(s.Models) != 0 {
			t.Errorf("defaultSession(%q) = %+v, want slug %q and no models", preset, s, slug)
		}
	}
	insts := []configInstance{
		{ID: "a", Tool: "goose", Slug: "kenari-id"},
		{ID: "b", Tool: "goose", Slug: "openrouter"},
		{ID: "c", Tool: "dsh", Slug: "openrouter"},
	}
	got := MatchingInstances(insts, "openrouter")
	if len(got) != 2 || got[0].ID != "b" || got[1].ID != "c" {
		t.Errorf("MatchingInstances(openrouter) = %+v, want [b c]", got)
	}
	if got := MatchingInstances(insts, "groq"); len(got) != 0 {
		t.Errorf("MatchingInstances(groq) = %+v, want none", got)
	}
}

func TestApplyTargets(t *testing.T) {
	t.Parallel()
	insts := []configInstance{
		{ID: "k1", Tool: "goose", Slug: "kenari-id"},
		{ID: "k2", Tool: "dsh", Slug: "kenari-id"},
		{ID: "o1", Tool: "goose", Slug: "openrouter"},
	}
	ids := func(list []configInstance) string {
		var parts []string
		for _, i := range list {
			parts = append(parts, i.ID)
		}
		return strings.Join(parts, ",")
	}
	activeOnly := &providerSession{Preset: "Kenari", Slug: "kenari-id", ActiveInstanceID: "k2"}
	if got := ids(ApplyTargets(insts, activeOnly)); got != "k2" {
		t.Errorf("active-only targets = %q, want k2", got)
	}
	all := &providerSession{Preset: "Kenari", Slug: "kenari-id", ActiveInstanceID: "k2", ApplyAllTabs: true}
	if got := ids(ApplyTargets(insts, all)); got != "k1,k2" {
		t.Errorf("all-tabs targets = %q, want k1,k2", got)
	}
	foreign := &providerSession{Preset: "Kenari", Slug: "kenari-id", ActiveInstanceID: "o1"}
	if got := ApplyTargets(insts, foreign); len(got) != 0 {
		t.Errorf("foreign active tab targets = %v, want none (no fallback)", got)
	}
	noSlug := &providerSession{Preset: "Custom", ActiveInstanceID: "k1"}
	if got := ApplyTargets(insts, noSlug); len(got) != 0 {
		t.Errorf("empty-slug targets = %v, want none", got)
	}
	if got := ApplyTargets(insts, nil); len(got) != 0 {
		t.Errorf("nil session targets = %v, want none", got)
	}
}

func TestHandleApplyCrossProviderGuard(t *testing.T) {
	dir := t.TempDir()
	kenariFile := filepath.Join(dir, "kenari-id.json")
	openrouterFile := filepath.Join(dir, "openrouter.json")
	kenariBefore := []byte("{\"name\":\"kenari-id\",\"display_name\":\"Kenari\",\"models\":[{\"name\":\"k-existing\"}]}\n")
	openrouterBefore := []byte("{\"name\":\"openrouter\",\"display_name\":\"OpenRouter\",\"models\":[{\"name\":\"or-existing\"}]}\n")
	if err := os.WriteFile(kenariFile, kenariBefore, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(openrouterFile, openrouterBefore, 0o600); err != nil {
		t.Fatal(err)
	}

	store, err := newStateStore(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("newStateStore: %v", err)
	}
	st := store.Snapshot()
	st.ActiveProvider = "OpenRouter"
	ensure := st.EnsureSession("OpenRouter")
	ensure.Base = "https://openrouter.ai/api/v1"
	ensure.EnvVar = "OPENROUTER_API_KEY"
	if _, err := store.Replace(st); err != nil {
		t.Fatalf("Replace: %v", err)
	}
	prevStore := defaultStore
	defaultStore = store
	defer func() { defaultStore = prevStore }()

	apply := func(slug, path string) (int, string) {
		body := `{"tool":"goose","path":"` + path + `","slug":"` + slug +
			`","prov":"OpenRouter","base":"https://openrouter.ai/api/v1","envVar":"OPENROUTER_API_KEY","models":[{"id":"or-new-model"}]}`
		req := httptest.NewRequest(http.MethodPost, "/api/apply", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handleApply(rec, req)
		return rec.Code, rec.Body.String()
	}

	code, body := apply("kenari-id", filepath.Join(dir, "<id>.json"))
	if code != http.StatusConflict {
		t.Fatalf("cross-provider apply status = %d, want 409; body=%s", code, body)
	}
	if !strings.Contains(body, "mismatch") {
		t.Errorf("cross-provider body = %s, want mismatch error", body)
	}
	if after, _ := os.ReadFile(kenariFile); string(after) != string(kenariBefore) {
		t.Fatalf("KENARI FILE WAS OVERWRITTEN by an OpenRouter apply:\nbefore: %s\nafter:  %s", kenariBefore, after)
	}

	code, body = apply("openrouter", filepath.Join(dir, "<id>.json"))
	if code != http.StatusOK {
		t.Fatalf("same-provider apply status = %d, want 200; body=%s", code, body)
	}
	orAfter, err := os.ReadFile(openrouterFile)
	if err != nil {
		t.Fatalf("read openrouter file: %v", err)
	}
	if !strings.Contains(string(orAfter), "or-new-model") {
		t.Errorf("openrouter file missing new model:\n%s", orAfter)
	}
	if after, _ := os.ReadFile(kenariFile); string(after) != string(kenariBefore) {
		t.Fatalf("KENARI FILE CHANGED during a same-provider OpenRouter apply:\nbefore: %s\nafter:  %s", kenariBefore, after)
	}
}

func TestSessionActiveTabs(t *testing.T) {
	t.Parallel()
	insts := []configInstance{
		{ID: "k1", Tool: "goose", Slug: "kenari-id"},
		{ID: "k2", Tool: "dsh", Slug: "kenari-id"},
		{ID: "o1", Tool: "goose", Slug: "openrouter"},
	}
	ken := &providerSession{Preset: "Kenari", Slug: "kenari-id", ActiveInstanceID: "k2"}
	if got := sessionActiveInstance(insts, ken); got != "k2" {
		t.Errorf("kenari active = %q, want k2 (its recorded tab)", got)
	}
	ken.ActiveInstanceID = "o1"
	if got := sessionActiveInstance(insts, ken); got != "k1" {
		t.Errorf("kenari active (foreign tab) = %q, want k1 (first own tab)", got)
	}
	ken.ActiveInstanceID = "gone"
	if got := sessionActiveInstance(insts, ken); got != "k1" {
		t.Errorf("kenari active (stale tab) = %q, want k1", got)
	}
	groq := &providerSession{Preset: "Groq", Slug: "groq"}
	if got := sessionActiveInstance(insts, groq); got != "" {
		t.Errorf("groq active = %q, want empty (no groq tabs)", got)
	}

	st := appState{
		Version: stateVersion, Instances: insts, ActiveID: "k1",
		ActiveProvider: "Kenari",
		Sessions: map[string]*providerSession{
			"Kenari":     {Preset: "Kenari", Slug: "kenari-id", ActiveInstanceID: "k2"},
			"OpenRouter": {Preset: "OpenRouter", Slug: "openrouter", ActiveInstanceID: "missing"},
			"Groq":       {Preset: "Groq", Slug: "groq", ActiveInstanceID: "k1"},
		},
	}
	out, err := normalizeAppState(st)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if got := out.SessionFor("Kenari").ActiveInstanceID; got != "k2" {
		t.Errorf("normalized kenari tab = %q, want k2", got)
	}
	if got := out.SessionFor("OpenRouter").ActiveInstanceID; got != "o1" {
		t.Errorf("normalized openrouter tab = %q, want o1 (fallback)", got)
	}
	if got := out.SessionFor("Groq").ActiveInstanceID; got != "" {
		t.Errorf("normalized groq tab = %q, want empty", got)
	}
	if out.ActiveID != "k2" {
		t.Errorf("legacy mirror ActiveID = %q, want k2 (active session's tab)", out.ActiveID)
	}

	v1 := appState{
		Version: 1, Revision: 3, ActiveID: "k2",
		Instances: insts,
		Provider:  providerState{Preset: "Kenari"},
	}
	out1, err := normalizeAppState(v1)
	if err != nil {
		t.Fatalf("normalize v1: %v", err)
	}
	if got := out1.SessionFor("Kenari").ActiveInstanceID; got != "k2" {
		t.Errorf("v1-migrated kenari tab = %q, want k2 (old global active)", got)
	}
}

func TestStateStoreRevisionConflict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s, err := newStateStore(path)
	if err != nil {
		t.Fatalf("newStateStore: %v", err)
	}
	saved0, err := s.Replace(s.Snapshot())
	if err != nil {
		t.Fatalf("seed Replace: %v", err)
	}
	snap := saved0
	snap.Instances = append(snap.Instances, configInstance{ID: "extra", Tool: "goose", Label: "extra", Path: "x.json", Slug: "kenari-id"})
	saved, err := s.Replace(snap)
	if err != nil {
		t.Fatalf("Replace rev %d: %v", snap.Revision, err)
	}
	if saved.Revision != snap.Revision+1 {
		t.Errorf("saved revision = %d, want %d", saved.Revision, snap.Revision+1)
	}
	if _, err := s.Replace(snap); !errors.Is(err, errRevisionConflict) {
		t.Errorf("stale Replace err = %v, want revision conflict", err)
	}
	zero := snap
	zero.Revision = 0
	if _, err := s.Replace(zero); !errors.Is(err, errRevisionConflict) {
		t.Errorf("zero-revision Replace err = %v, want revision conflict", err)
	}
}
