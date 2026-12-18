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
