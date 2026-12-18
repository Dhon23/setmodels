package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGooseApplyPreservesUnknownFieldsAndKeyOrder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "kenari-id.json")
	before := `{
  "setup_steps": ["a"],
  "name": "kenari-id",
  "headers": {"X-Test": "1"},
  "display_name": "Old",
  "models": [{"name": "old-1"}],
  "dynamic_models": true,
  "api_key_env": "OLD_KEY",
  "base_url": "https://old.example/v1/chat/completions",
  "description": "old"
}
`
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	tools := true
	models := []modelInfo{
		{ID: "m-new", Name: "New", ContextLength: 128000, MaxOutput: 8192, Reasoning: true, ToolCall: true},
		{ID: "m-plain"},
	}
	_ = tools
	ids, err := gooseTarget{}.Apply(applyRequest{
		Path: path, Slug: "kenari-id", Prov: "Kenari", Base: "https://kenari.id/v1",
		Models: models, EnvVar: "KENARI_ID_API_KEY",
	})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(ids) != 2 || ids[0] != "m-new" || ids[1] != "m-plain" {
		t.Fatalf("ids = %v", ids)
	}
	afterBytes, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	after := string(afterBytes)
	for _, want := range []string{
		`"setup_steps"`,
		`"headers"`,
		`"dynamic_models": true`,
		`"name": "kenari-id"`,
		`"display_name": "Kenari"`,
		`"api_key_env": "KENARI_ID_API_KEY"`,
		`"base_url": "https://kenari.id/v1/chat/completions"`,
	} {
		if !strings.Contains(after, want) {
			t.Errorf("output missing %s\n%s", want, after)
		}
	}
	if strings.Contains(after, "old-1") {
		t.Errorf("old model survived:\n%s", after)
	}
	idxSetup := strings.Index(after, `"setup_steps"`)
	idxName := strings.Index(after, `"name"`)
	idxHeaders := strings.Index(after, `"headers"`)
	if idxSetup < 0 || idxSetup >= idxName || idxName >= idxHeaders {
		t.Errorf("key order changed: setup=%d name=%d headers=%d\n%s", idxSetup, idxName, idxHeaders, after)
	}
	var doc struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(afterBytes, &doc); err != nil {
		t.Fatalf("output not valid JSON: %v", err)
	}
	if len(doc.Models) != 2 {
		t.Fatalf("models = %d, want 2: %s", len(doc.Models), after)
	}
	if doc.Models[0]["name"] != "m-new" || doc.Models[0]["reasoning"] != true {
		t.Errorf("first model = %v", doc.Models[0])
	}
	if _, ok := doc.Models[1]["context_limit"]; !ok {
		t.Errorf("second model missing context_limit key: %v", doc.Models[1])
	}
}

func TestGooseApplyMissingFileErrors(t *testing.T) {
	t.Parallel()
	_, err := gooseTarget{}.Apply(applyRequest{
		Path: filepath.Join(t.TempDir(), "nope.json"), Slug: "x", Prov: "X",
		Models: []modelInfo{{ID: "m"}}, EnvVar: "K",
	})
	if err == nil {
		t.Fatal("Apply on missing file succeeded, want error")
	}
}

func TestBuildOrderedModelsSchemaOrder(t *testing.T) {
	t.Parallel()
	gm := []map[string]any{
		{"name": "m1", "context_limit": nil, "max_output_tokens": int64(10), "input_token_cost": nil, "output_token_cost": nil, "currency": "USD", "supports_cache_control": true, "reasoning": false, "supports_vision": true},
	}
	raw := buildOrderedModels(gm)
	s := string(raw)
	keys := []string{`"name"`, `"context_limit"`, `"max_output_tokens"`, `"input_token_cost"`, `"output_token_cost"`, `"currency"`, `"supports_cache_control"`, `"reasoning"`, `"supports_vision"`}
	last := -1
	for _, k := range keys {
		idx := strings.Index(s, k)
		if idx < 0 {
			t.Fatalf("missing %s in %s", k, s)
		}
		if idx <= last {
			t.Errorf("key %s out of order in %s", k, s)
		}
		last = idx
	}
	if extra := strings.Count(s, `"effort"`); extra != 0 {
		t.Errorf("unexpected effort key in %s", s)
	}
}

func TestOrderedRewriteAppendsMissingManagedKeys(t *testing.T) {
	t.Parallel()
	data := []byte("{\n  \"name\": \"x\"\n}\n")
	out, err := orderedRewrite(data, map[string]json.RawMessage{
		"models":   json.RawMessage(`[{"name":"m"}]`),
		"base_url": json.RawMessage(`"https://x/v1/chat/completions"`),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{`"name": "x"`, `"models"`, `"base_url"`} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %s in %s", want, s)
		}
	}
	if strings.Contains(s, " : ") {
		t.Errorf("space-before-colon artifact left in %s", s)
	}
}
