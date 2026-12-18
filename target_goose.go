package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

func hasImageInput(m modelInfo) bool {
	if m.Modalities == nil {
		return false
	}
	for _, in := range m.Modalities.Input {
		if in == "image" {
			return true
		}
	}
	return false
}

func chatEndpoint(base string) string {
	b := strings.TrimRight(base, "/")
	if !strings.HasSuffix(b, "/chat/completions") {
		b += "/chat/completions"
	}
	return b
}

type gooseTarget struct{}

func (gooseTarget) Tool() string   { return "goose" }
func (gooseTarget) Format() string { return "JSON — ~/.config/goose/custom_providers/<id>.json" }
func (gooseTarget) DefaultPath() string {

	return "~/.config/goose/custom_providers/<id>.json"
}

func (gooseTarget) Render(prov, base string, models []modelInfo, envVar string) string {
	return renderGoose(prov, base, models, envVar)
}

func gooseApply(data []byte, req applyRequest) ([]byte, error) {
	gm := make([]map[string]any, 0, len(req.Models))
	for _, m := range req.Models {
		entry := map[string]any{
			"name":                   m.ID,
			"context_limit":          nil,
			"max_output_tokens":      nil,
			"input_token_cost":       nil,
			"output_token_cost":      nil,
			"currency":               nil,
			"supports_cache_control": true,
			"reasoning":              m.Reasoning,
			"supports_vision":        hasImageInput(m),
		}
		if m.ContextLength > 0 {
			entry["context_limit"] = m.ContextLength
		}
		if m.MaxOutput > 0 {
			entry["max_output_tokens"] = m.MaxOutput
		}
		if m.Pricing != nil {
			if m.Pricing.Input != nil {
				entry["input_token_cost"] = *m.Pricing.Input
			}
			if m.Pricing.Output != nil {
				entry["output_token_cost"] = *m.Pricing.Output
			}
			if m.Pricing.Currency != "" {
				entry["currency"] = m.Pricing.Currency
			}
		}
		gm = append(gm, entry)
	}

	modelsRaw := buildOrderedModels(gm)

	replacements := map[string]json.RawMessage{
		"name":         mustMarshal(req.Slug),
		"display_name": mustMarshal(req.Prov),
		"api_key_env":  mustMarshal(req.EnvVar),
		"base_url":     mustMarshal(chatEndpoint(req.Base)),
		"description":  mustMarshal(fmt.Sprintf("Managed by setmodels from %s/models", strings.TrimRight(req.Base, "/"))),
		"models":       modelsRaw,
	}
	return orderedRewrite(data, replacements)
}

func buildOrderedModels(entries []map[string]any) json.RawMessage {
	var b bytes.Buffer
	b.WriteString("[\n")
	for i, e := range entries {
		comma := ","
		if i == len(entries)-1 {
			comma = ""
		}
		b.WriteString("  {\n")
		b.WriteString("    \"name\": " + string(mustMarshal(e["name"])) + ",\n")
		b.WriteString("    \"context_limit\": " + valueOr(e["context_limit"]) + ",\n")
		b.WriteString("    \"max_output_tokens\": " + valueOr(e["max_output_tokens"]) + ",\n")
		b.WriteString("    \"input_token_cost\": " + valueOr(e["input_token_cost"]) + ",\n")
		b.WriteString("    \"output_token_cost\": " + valueOr(e["output_token_cost"]) + ",\n")
		b.WriteString("    \"currency\": " + valueOr(e["currency"]) + ",\n")
		b.WriteString("    \"supports_cache_control\": " + fmt.Sprintf("%v", e["supports_cache_control"]) + ",\n")
		b.WriteString("    \"reasoning\": " + fmt.Sprintf("%v", e["reasoning"]) + ",\n")
		b.WriteString("    \"supports_vision\": " + fmt.Sprintf("%v", e["supports_vision"]) + "\n")
		b.WriteString("  }" + comma + "\n")
	}
	b.WriteString("]")
	return json.RawMessage(b.String())
}

func valueOr(v any) string {
	if v == nil {
		return "null"
	}
	return string(mustMarshal(v))
}

func mustMarshal(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}

func gooseRegistered(data []byte) ([]string, error) {
	var doc struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("goose provider file: %w", err)
	}
	ids := make([]string, 0, len(doc.Models))
	for _, m := range doc.Models {
		ids = append(ids, m.Name)
	}
	return ids, nil
}

func (gooseTarget) providerPath(path, slug string) string {

	if strings.Contains(path, "<id>") {
		return expandPath(strings.ReplaceAll(path, "<id>", slug))
	}
	return expandPath(path)
}

func (gooseTarget) FilePath(path, slug string) string {
	return gooseTarget{}.providerPath(path, slug)
}

func (gooseTarget) ReadFile(path, slug string) ([]byte, error) {
	return os.ReadFile(gooseTarget{}.FilePath(path, slug))
}

func (gooseTarget) Registered(path, slug string) ([]string, error) {
	data, err := os.ReadFile(gooseTarget{}.providerPath(path, slug))
	if err != nil {
		return nil, err
	}
	return gooseRegistered(data)
}

func (gooseTarget) Apply(req applyRequest) ([]string, error) {
	p := gooseTarget{}.providerPath(req.Path, req.Slug)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("apply %s: %w", p, err)
	}
	out, err := gooseApply(data, req)
	if err != nil {
		return nil, err
	}
	if err := atomicWrite(p, out); err != nil {
		return nil, err
	}
	return gooseRegistered(out)
}
