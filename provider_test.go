package main

import (
	"strings"
	"testing"
)

func TestKenariParseModels(t *testing.T) {
	t.Parallel()
	body := []byte(`{"data":[{"id":"m1","context_length":128000},{"id":"m2"}]}`)
	models, err := kenariProvider{}.ParseModels(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "m1" || models[0].ContextLength != 128000 {
		t.Fatalf("models = %+v", models)
	}
}

func TestOpenRouterParseModelsNormalizesOwnersAndPricing(t *testing.T) {
	t.Parallel()
	body := []byte(`{"data":[{"id":"acme/m1","name":"M One","context_length":200000,"architecture":{"modality":"text->text"},"pricing":{"prompt":"0.000001","completion":"0.000002"},"top_provider":{"max_completion_tokens":4096},"supported_parameters":["tools"]}]}`)
	models, err := openrouterProvider{}.ParseModels(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v", models)
	}
	m := models[0]
	if m.Owner != "acme" {
		t.Errorf("owner = %q, want acme", m.Owner)
	}
	if m.MaxOutput != 4096 {
		t.Errorf("max output = %d, want 4096", m.MaxOutput)
	}
	if m.Pricing == nil || m.Pricing.Input == nil || *m.Pricing.Input != 1 {
		t.Errorf("pricing = %+v, want input 1 USD/1M", m.Pricing)
	}
	if !m.ToolCall {
		t.Errorf("toolcall = false, want true")
	}
}

func TestGenericParseModelsShapes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{name: "data", body: `{"data":[{"id":"a"}]}`, want: 1},
		{name: "models", body: `{"models":[{"id":"a"},{"id":"b"}]}`, want: 2},
		{name: "bare", body: `[{"id":"a"}]`, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			models, err := genericProvider{}.ParseModels([]byte(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			if len(models) != tc.want {
				t.Errorf("got %d models, want %d", len(models), tc.want)
			}
		})
	}
	gp := genericProvider{}
	if _, err := gp.ParseModels([]byte(`not json`)); err == nil {
		t.Error("invalid JSON parsed without error")
	}
}

func TestFindProviderFallback(t *testing.T) {
	t.Parallel()
	if got := findProvider("Kenari").Name(); got != "Kenari" {
		t.Errorf("kenari provider = %q", got)
	}
	if got := findProvider("nope").Name(); got != (genericProvider{}).Name() {
		t.Errorf("fallback = %q", got)
	}
	if got := findProvider(""); got == nil {
		t.Error("empty name fell through")
	}
}

func TestQuoteInDisplayNameEscapedInGooseRender(t *testing.T) {
	t.Parallel()
	out := renderGoose(`Bad "Name"`, "https://x/v1", []modelInfo{{ID: "m1"}}, "KEY")
	if strings.Contains(out, `"Bad "Name""`) {
		t.Errorf("unescaped quote in goose render:\n%s", out)
	}
	if !strings.Contains(out, `"Bad \"Name\""`) {
		t.Errorf("expected escaped display name:\n%s", out)
	}
}

func TestOpencodeApplyPluralProvidersExistingBlock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/opencode.jsonc"
	orig := "{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"providers\": {\n    \"kenari-id\": {\n      \"name\": \"Kenari ID\",\n      \"env\": [\"CUSTOM_KENARI_ID_API_KEY\"],\n      \"package\": \"@opencode/ai/providers/openai-compatible\",\n      \"settings\": {\n        \"baseURL\": \"https://kenari.id/v1\"\n      },\n      \"models\": {\n        \"old-model\": {\n          \"name\": \"Old\"\n        }\n      }\n    }\n  },\n  \"agent\": {}\n}\n"
	if err := writeTestFile(path, []byte(orig)); err != nil {
		t.Fatal(err)
	}
	models := []modelInfo{{ID: "deepseek-v4-1-flash", Name: "DeepSeek V4.1 Flash", ContextLength: 1000000, MaxOutput: 384000, Reasoning: true, ReasoningLevels: []string{"low", "high", "max"}, ToolCall: true}}
	models[0].Modalities = &struct {
		Input  []string `json:"input,omitempty"`
		Output []string `json:"output,omitempty"`
	}{Input: []string{"text", "image"}, Output: []string{"text"}}
	ids, err := opencodeTarget{}.Apply(applyRequest{Path: path, Slug: "kenari-id", Prov: "Kenari", Base: "https://kenari.id/v1", Models: models, EnvVar: "KENARI_ID_API_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != "deepseek-v4-1-flash" {
		t.Fatalf("ids = %v", ids)
	}
	data, _ := readTestFile(path)
	s := string(data)
	for _, want := range []string{`"deepseek-v4-1-flash"`, `"package"`, `"settings"`, `"baseURL": "https://kenari.id/v1"`, `"tools": true`, `"effort"`, `"agent"`} {
		if !strings.Contains(s, want) {
			t.Errorf("plural apply missing %s:\n%s", want, s)
		}
	}
	for _, bad := range []string{`"npm"`, `"options"`, `"tool_call"`, `old-model`} {
		if strings.Contains(s, bad) {
			t.Errorf("plural apply leaked singular/old marker %s:\n%s", bad, s)
		}
	}
	reg, err := opencodeTarget{}.Registered(path, "kenari-id")
	if err != nil {
		t.Fatal(err)
	}
	if len(reg) != 1 || reg[0] != "deepseek-v4-1-flash" {
		t.Fatalf("Registered = %v, want [deepseek-v4-1-flash]", reg)
	}
}

func TestOpencodeApplyPluralProvidersNewBlock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/opencode.jsonc"
	if err := writeTestFile(path, []byte("{\n  \"$schema\": \"https://opencode.ai/config.json\",\n  \"providers\": {}\n}\n")); err != nil {
		t.Fatal(err)
	}
	_, err := opencodeTarget{}.Apply(applyRequest{Path: path, Slug: "kenari-id", Prov: "Kenari", Base: "https://kenari.id/v1", Models: []modelInfo{{ID: "m1", Name: "M1"}}, EnvVar: "KENARI_ID_API_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := readTestFile(path)
	s := string(data)
	for _, want := range []string{`"kenari-id"`, `"package"`, `"settings"`} {
		if !strings.Contains(s, want) {
			t.Errorf("plural new block missing %s:\n%s", want, s)
		}
	}
	if strings.Contains(s, `"npm"`) {
		t.Errorf("plural new block leaked singular shape:\n%s", s)
	}
	reg, err := opencodeTarget{}.Registered(path, "kenari-id")
	if err != nil || len(reg) != 1 || reg[0] != "m1" {
		t.Fatalf("Registered = %v err=%v", reg, err)
	}
}

func TestOpencodeRegisteredPluralProviders(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/opencode.jsonc"
	content := "{\n  \"providers\": {\n    \"kenari-id\": {\n      \"name\": \"Kenari ID\",\n      \"models\": {\n        \"b-model\": { \"name\": \"B\" },\n        \"a-model\": { \"name\": \"A\" }\n      }\n    }\n  }\n}\n"
	if err := writeTestFile(path, []byte(content)); err != nil {
		t.Fatal(err)
	}
	got, err := opencodeTarget{}.Registered(path, "kenari-id")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "a-model" || got[1] != "b-model" {
		t.Fatalf("Registered = %v, want [a-model b-model]", got)
	}
}

func TestQuoteInProviderEscapedInOpencodeApply(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := dir + "/opencode.jsonc"
	if err := writeTestFile(path, []byte("{\n  \"provider\": {}\n}\n")); err != nil {
		t.Fatal(err)
	}
	_, err := opencodeTarget{}.Apply(applyRequest{
		Path: path, Slug: "bad-slug", Prov: `Bad "Name"`, Base: "https://x/v1",
		Models: []modelInfo{{ID: "m1"}}, EnvVar: "KEY",
	})
	if err != nil {
		t.Fatal(err)
	}
	data, err := readTestFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s := string(data)
	if strings.Contains(s, `"Bad "Name""`) {
		t.Errorf("unescaped quote in opencode file:\n%s", s)
	}
	if !strings.Contains(s, `"Bad \"Name\""`) {
		t.Errorf("expected escaped name:\n%s", s)
	}
}
