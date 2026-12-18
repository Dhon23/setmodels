package main

import (
	"fmt"
	"os"
	"strings"

	yaml "go.yaml.in/yaml/v4"
)

type dshTarget struct{}

func (dshTarget) Tool() string   { return "dsh" }
func (dshTarget) Format() string { return "YAML — ~/.dsh/profiles/<profile>/cordis.patch.yml" }
func (dshTarget) DefaultPath() string {
	return "~/.dsh/profiles/acp/cordis.patch.yml"
}

func (dshTarget) Render(prov, base string, models []modelInfo, envVar string) string {
	return renderDSH(prov, base, models, envVar)
}

type dshAnchors struct {
	modelsHeaderLine int
	modelsEndLine    int
	defaultLine      int
	entryExists      bool
}

func findDSHAnchors(lines []string) dshAnchors {
	a := dshAnchors{modelsHeaderLine: -1, modelsEndLine: -1, defaultLine: -1}
	inLLM := false
	for i, l := range lines {
		if strings.HasPrefix(l, "- id: llm-pi-ai") {
			inLLM = true
			a.entryExists = true
			continue
		}
		if strings.HasPrefix(l, "- id:") {
			inLLM = false
		}
		if inLLM && l == "        models:" {
			a.modelsHeaderLine = i

			for j := i + 1; j < len(lines); j++ {
				t := strings.TrimSpace(lines[j])
				if t == "" {
					continue
				}
				if strings.HasPrefix(lines[j], "        - ") || strings.HasPrefix(lines[j], "          ") {
					continue
				}
				a.modelsEndLine = j
				break
			}
			if a.modelsEndLine < 0 {
				a.modelsEndLine = len(lines)
			}
		}
		if strings.HasPrefix(l, "    model: ") && a.defaultLine < 0 && len(lines) > i {

			for j := i; j >= 0; j-- {
				if strings.HasPrefix(lines[j], "- id: agent-default-model") {
					a.defaultLine = i
					break
				}
				if strings.HasPrefix(lines[j], "- id:") && j != i {
					break
				}
			}
		}
	}
	return a
}

func (dshTarget) FilePath(path, slug string) string {
	return expandPath(path)
}

func (dshTarget) ReadFile(path, slug string) ([]byte, error) {
	return os.ReadFile((dshTarget{}).FilePath(path, slug))
}

func (dshTarget) Registered(path, slug string) ([]string, error) {
	data, err := os.ReadFile(expandPath(path))
	if err != nil {
		return nil, err
	}

	var doc yaml.Node
	if err := yaml.Load(data, &doc); err != nil {
		return nil, err
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		return nil, fmt.Errorf("no llm-pi-ai provider patch for %q found", slug)
	}
	root := doc.Content[0]
	if root.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("no llm-pi-ai provider patch for %q found", slug)
	}
	for _, entryNode := range root.Content {
		var e struct {
			ID     string         `yaml:"id"`
			Config map[string]any `yaml:"config"`
		}
		if err := entryNode.Decode(&e); err != nil {

			continue
		}
		if e.ID != "llm-pi-ai" {
			continue
		}
		provs, _ := e.Config["providers"].(map[string]any)
		provCfg, _ := provs[slug].(map[string]any)
		models, _ := provCfg["models"].([]any)
		ids := make([]string, 0, len(models))
		for _, mm := range models {
			if entry, ok := mm.(map[string]any); ok {
				if id, ok := entry["id"].(string); ok {
					ids = append(ids, id)
				}
			}
		}
		return ids, nil
	}
	return nil, fmt.Errorf("no llm-pi-ai provider patch for %q found", slug)
}

func dshInputModalities(m modelInfo) []string {
	var out []string
	if m.Modalities != nil {
		for _, in := range m.Modalities.Input {
			if in == "text" || in == "image" {
				out = append(out, in)
			}
		}
	}
	if len(out) == 0 {
		out = []string{"text"}
	}
	return out
}

func dshReasoningLevels(m modelInfo) []string {
	var out []string
	for _, lvl := range m.ReasoningLevels {
		switch lvl {
		case "off", "minimal", "low", "medium", "high", "xhigh", "max":
			out = append(out, lvl)
		}
	}
	if len(out) == 0 {
		out = []string{"medium"}
	}
	return out
}

func buildDSHModelLines(models []modelInfo) []string {
	var out []string
	for _, m := range models {
		out = append(out, "        - id: "+m.ID)
		out = append(out, "          name: "+m.ID)
		if m.ContextLength > 0 {
			out = append(out, fmt.Sprintf("          contextWindow: %d", m.ContextLength))
		}
		if m.MaxOutput > 0 {
			out = append(out, fmt.Sprintf("          maxTokens: %d", m.MaxOutput))
		}
		out = append(out, "          input:")
		for _, in := range dshInputModalities(m) {
			out = append(out, "            - "+in)
		}
		if m.Reasoning {
			levels := dshReasoningLevels(m)
			out = append(out, "          reasoningEfforts:")
			for _, lvl := range levels {
				out = append(out, "            "+lvl+": "+lvl)
			}
		} else {
			out = append(out, "          reasoningEfforts: false")
		}
	}
	return out
}

func (dshTarget) Apply(req applyRequest) ([]string, error) {
	p := expandPath(req.Path)
	data, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("apply %s: %w", p, err)
	}
	lines := strings.Split(string(data), "\n")
	a := findDSHAnchors(lines)
	if !a.entryExists {
		return nil, fmt.Errorf("no llm-pi-ai patch entry found in %s — add the entry skeleton once first", p)
	}
	if a.modelsHeaderLine < 0 {
		return nil, fmt.Errorf("llm-pi-ai entry has no models list in %s", p)
	}

	modelLines := buildDSHModelLines(req.Models)
	newLines := append([]string{}, lines[:a.modelsHeaderLine+1]...)
	newLines = append(newLines, modelLines...)
	newLines = append(newLines, lines[a.modelsEndLine:]...)

	for i := range newLines {
		if strings.HasPrefix(newLines[i], "- id: agent-default-model") {
			for j := i + 1; j < len(newLines); j++ {
				if strings.HasPrefix(newLines[j], "- id:") {
					break
				}
				if strings.HasPrefix(newLines[j], "    model: ") {
					newLines[j] = "    model: " + req.Models[0].ID
					break
				}
			}
			break
		}
	}

	for i := range newLines {
		if strings.HasPrefix(newLines[i], "        apiKeyEnv: ") {
			newLines[i] = "        apiKeyEnv: " + req.EnvVar
		}
		if strings.HasPrefix(newLines[i], "        baseURL: ") && req.Base != "" {
			newLines[i] = "        baseURL: " + req.Base
		}
		if strings.HasPrefix(newLines[i], "        displayName: ") {
			newLines[i] = "        displayName: " + req.Prov
		}
	}

	if err := atomicWrite(p, []byte(strings.Join(newLines, "\n"))); err != nil {
		return nil, fmt.Errorf("apply %s: %w", p, err)
	}

	ids := make([]string, 0, len(req.Models))
	for _, m := range req.Models {
		ids = append(ids, m.ID)
	}
	sortStrings(ids)
	return ids, nil
}
