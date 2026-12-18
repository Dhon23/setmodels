package main

import "fmt"

type applyRequest struct {
	Path   string
	Slug   string
	Prov   string
	Base   string
	Models []modelInfo
	EnvVar string
}

type configTarget interface {
	Tool() string

	Format() string

	Render(prov, base string, models []modelInfo, envVar string) string

	DefaultPath() string

	Registered(path, slug string) ([]string, error)

	Apply(req applyRequest) ([]string, error)

	FilePath(path, slug string) string

	ReadFile(path, slug string) ([]byte, error)
}

var targets = []configTarget{
	gooseTarget{},
	dshTarget{},
	opencodeTarget{},
}

func findTarget(tool string) (configTarget, error) {
	for _, t := range targets {
		if t.Tool() == tool {
			return t, nil
		}
	}
	return nil, fmt.Errorf("unknown tool %q", tool)
}

func configSnippets(prov, base string, models []modelInfo, envVar string) []configSnippet {
	snips := make([]configSnippet, 0, len(targets))
	for _, t := range targets {
		snips = append(snips, configSnippet{
			Tool:    t.Tool(),
			Format:  t.Format(),
			Content: t.Render(prov, base, models, envVar),
		})
	}
	return snips
}
