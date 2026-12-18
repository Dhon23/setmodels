package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

type openrouterProvider struct{}

func (openrouterProvider) Name() string       { return "OpenRouter" }
func (openrouterProvider) BaseURL() string    { return "https://openrouter.ai" }
func (openrouterProvider) ModelsPath() string { return "/api/v1/models" }
func (openrouterProvider) EnvVar() string     { return "OPENROUTER_API_KEY" }
func (openrouterProvider) DocsURL() string    { return "https://openrouter.ai/docs" }

type openrouterEntry struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ContextLength int64  `json:"context_length"`
	Architecture  struct {
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	} `json:"architecture"`
	TopProvider struct {
		MaxCompletionTokens int64 `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Reasoning struct {
		SupportedEfforts []string `json:"supported_efforts"`
	} `json:"reasoning"`
	SupportedParams []string `json:"supported_parameters"`
	Pricing         struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
	} `json:"pricing"`
}

func (openrouterProvider) ParseModels(body []byte) ([]modelInfo, error) {
	var env struct {
		Data []openrouterEntry `json:"data"`
	}
	if err := json.Unmarshal(body, &env); err != nil || len(env.Data) == 0 {
		return nil, fmt.Errorf("expected {\"data\":[...]} from OpenRouter")
	}
	models := make([]modelInfo, 0, len(env.Data))
	for _, e := range env.Data {
		if e.ID == "" {
			continue
		}
		m := modelInfo{
			ID:            e.ID,
			Name:          e.Name,
			Owner:         ownerFromID(e.ID),
			ContextLength: e.ContextLength,
			MaxOutput:     e.TopProvider.MaxCompletionTokens,
			Reasoning:     len(e.Reasoning.SupportedEfforts) > 0,
			ToolCall:      contains(e.SupportedParams, "tools"),
		}
		m.ReasoningLevels = withoutNone(e.Reasoning.SupportedEfforts)
		if e.Architecture.InputModalities != nil {
			m.Modalities = &struct {
				Input  []string `json:"input,omitempty"`
				Output []string `json:"output,omitempty"`
			}{Input: e.Architecture.InputModalities, Output: e.Architecture.OutputModalities}
		}

		if p := parseUSDTokens(e.Pricing.Prompt); p != nil {
			m.Pricing = &struct {
				Input     *float64 `json:"input,omitempty"`
				Output    *float64 `json:"output,omitempty"`
				CacheRead *float64 `json:"cache_read,omitempty"`
				Currency  string   `json:"currency,omitempty"`
				Free      bool     `json:"free,omitempty"`
				Unit      string   `json:"unit,omitempty"`
			}{Input: p, Output: parseUSDTokens(e.Pricing.Completion), Currency: "USD"}
		}
		models = append(models, m)
	}
	return models, nil
}

func ownerFromID(id string) string {
	if i := strings.Index(id, "/"); i > 0 {
		return id[:i]
	}
	return ""
}

func parseUSDTokens(s string) *float64 {
	if s == "" {
		return nil
	}
	var v float64
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return nil
	}
	v *= 1e6
	return &v
}

func contains(ss []string, want string) bool {
	for _, s := range ss {
		if s == want {
			return true
		}
	}
	return false
}

func withoutNone(ss []string) []string {
	out := ss[:0:0]
	for _, s := range ss {
		if s != "none" {
			out = append(out, s)
		}
	}
	return out
}
