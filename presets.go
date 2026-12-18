package main

type preset struct {
	Name   string
	Base   string
	Path   string
	EnvVar string
	Docs   string
}

var extraPresets = []preset{
	{Name: "OpenAI", Base: "https://api.openai.com", Path: "/v1/models", EnvVar: "OPENAI_API_KEY", Docs: "https://platform.openai.com/docs"},
	{Name: "Groq", Base: "https://api.groq.com", Path: "/openai/v1/models", EnvVar: "GROQ_API_KEY", Docs: "https://console.groq.com/docs"},
	{Name: "Ollama (local)", Base: "http://localhost:11434", Path: "/v1/models", EnvVar: "", Docs: "https://ollama.com"},
	{Name: "LM Studio (local)", Base: "http://localhost:1234", Path: "/v1/models", EnvVar: "", Docs: "https://lmstudio.ai"},
}

func presetList() []preset {
	out := make([]preset, 0, len(providers)+len(extraPresets))
	for _, p := range providers {
		if p.Name() == (genericProvider{}).Name() {

			continue
		}
		out = append(out, preset{
			Name:   p.Name(),
			Base:   p.BaseURL(),
			Path:   p.ModelsPath(),
			EnvVar: p.EnvVar(),
			Docs:   p.DocsURL(),
		})
	}
	out = append(out, extraPresets...)
	out = append(out, preset{Name: (genericProvider{}).Name()})
	return out
}
