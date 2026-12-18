package main

type provider interface {
	Name() string

	BaseURL() string

	ModelsPath() string

	EnvVar() string

	DocsURL() string

	ParseModels(body []byte) ([]modelInfo, error)
}

var providers = []provider{
	kenariProvider{},
	openrouterProvider{},
	genericProvider{},
}

func findProvider(name string) provider {
	for _, p := range providers {
		if p.Name() == name {
			return p
		}
	}
	return genericProvider{}
}
