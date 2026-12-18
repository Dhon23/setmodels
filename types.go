package main

type modelInfo struct {
	ID    string `json:"id"`
	Name  string `json:"name,omitempty"`
	Owner string `json:"owned_by,omitempty"`

	ReleaseDate     string   `json:"release_date,omitempty"`
	ContextLength   int64    `json:"context_length,omitempty"`
	MaxOutput       int64    `json:"max_output_tokens,omitempty"`
	Reasoning       bool     `json:"reasoning,omitempty"`
	ReasoningLevels []string `json:"reasoning_options,omitempty"`
	ToolCall        bool     `json:"tool_call,omitempty"`
	Pricing         *struct {
		Input     *float64 `json:"input,omitempty"`
		Output    *float64 `json:"output,omitempty"`
		CacheRead *float64 `json:"cache_read,omitempty"`
		Currency  string   `json:"currency,omitempty"`
		Free      bool     `json:"free,omitempty"`
		Unit      string   `json:"unit,omitempty"`
	} `json:"pricing,omitempty"`
	Modalities *struct {
		Input  []string `json:"input,omitempty"`
		Output []string `json:"output,omitempty"`
	} `json:"modalities,omitempty"`
}

type modelsResponse struct {
	Data   []modelInfo `json:"data"`
	Models []modelInfo `json:"models"`
}

type fetchRequest struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
	Path     string `json:"path"`
	APIKey   string `json:"apiKey"`
}

type fetchResult struct {
	Models []modelInfo `json:"models"`
	Error  string      `json:"error,omitempty"`
}

type configSnippet struct {
	Tool    string `json:"tool"`
	Format  string `json:"format"`
	Content string `json:"content"`
}
