package main

import (
	"encoding/json"
	"errors"
)

type genericProvider struct{}

func (genericProvider) Name() string       { return "Custom" }
func (genericProvider) BaseURL() string    { return "" }
func (genericProvider) ModelsPath() string { return "/v1/models" }
func (genericProvider) EnvVar() string     { return "" }
func (genericProvider) DocsURL() string    { return "" }

func (genericProvider) ParseModels(body []byte) ([]modelInfo, error) {

	var wrapped modelsResponse
	if err := json.Unmarshal(body, &wrapped); err == nil && (len(wrapped.Data) > 0 || len(wrapped.Models) > 0) {
		return append(wrapped.Data, wrapped.Models...), nil
	}
	var bare []modelInfo
	if err := json.Unmarshal(body, &bare); err == nil && len(bare) > 0 {
		return bare, nil
	}
	return nil, errors.New("unexpected JSON shape (expected {\"data\":[...]})")
}
