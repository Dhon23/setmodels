package main

import (
	"encoding/json"
	"fmt"
)

type kenariProvider struct{}

func (kenariProvider) Name() string       { return "Kenari" }
func (kenariProvider) BaseURL() string    { return "https://kenari.id/v1" }
func (kenariProvider) ModelsPath() string { return "/models" }
func (kenariProvider) EnvVar() string     { return "KENARI_ID_API_KEY" }
func (kenariProvider) DocsURL() string    { return "https://kenari.id" }

type kenariEnvelope struct {
	Data []json.RawMessage `json:"data"`
}

func (kenariProvider) ParseModels(body []byte) ([]modelInfo, error) {
	var env kenariEnvelope
	if err := json.Unmarshal(body, &env); err != nil || len(env.Data) == 0 {
		return nil, fmt.Errorf("expected {\"data\":[...]} from Kenari")
	}
	models := make([]modelInfo, 0, len(env.Data))
	for _, raw := range env.Data {
		var m modelInfo
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		if m.ID != "" {
			models = append(models, m)
		}
	}
	return models, nil
}
