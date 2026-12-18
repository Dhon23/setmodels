package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
)

type opencodeTarget struct{}

func (opencodeTarget) Tool() string   { return "opencode" }
func (opencodeTarget) Format() string { return "JSONC — ~/.config/opencode/opencode.jsonc" }
func (opencodeTarget) DefaultPath() string {
	return "~/.config/opencode/opencode.jsonc"
}

func (opencodeTarget) Render(prov, base string, models []modelInfo, envVar string) string {
	return renderOpencode(prov, base, models, envVar)
}

var lineComment = regexp.MustCompile(`(?m)^s*//.*$`)

func findJSONObject(s string, start int) (int, int) {
	i := strings.IndexByte(s[start:], '{')
	if i < 0 {
		return -1, -1
	}
	open := start + i
	depth := 0
	inStr := false
	esc := false
	for k := open; k < len(s); k++ {
		c := s[k]
		if inStr {
			switch {
			case esc:
				esc = false
			case c == '\\':
				esc = true
			case c == '"':
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return open, k + 1
			}
		}
	}
	return -1, -1
}

// ocWrapper is the top-level key holding provider blocks. OpenCode's
// current schema uses "providers" (plural); the deprecated singular
// "provider" (ProviderConfig) is still honoured when present. setmodels
// must never emit the singular shape into a plural file (or vice versa):
// the two schemas have different block fields (npm/options vs
// package/settings) and different per-model capability shapes.
type ocWrapper int

const (
	ocWrapperNone ocWrapper = iota
	ocWrapperSingular
	ocWrapperPlural
)

func (opencodeTarget) locate2(raw, slug string) (pOpen, pClose, sOpen, sClose int, w ocWrapper) {
	for _, cand := range []struct {
		key string
		w   ocWrapper
	}{{`"providers"`, ocWrapperPlural}, {`"provider"`, ocWrapperSingular}} {
		pKey := strings.Index(raw, cand.key)
		if pKey < 0 {
			continue
		}
		po, pc := findJSONObject(raw, pKey)
		if po < 0 {
			continue
		}
		inside := raw[po:pc]
		rel := strings.Index(inside, "\""+slug+"\"")
		if rel < 0 {
			return po, pc, -1, -1, cand.w
		}
		so, sc := findJSONObject(inside, rel)
		if so < 0 {
			return po, pc, -1, -1, cand.w
		}
		return po, pc, po + so, po + sc, cand.w
	}
	return -1, -1, -1, -1, ocWrapperNone
}

func (opencodeTarget) locate(raw, slug string) (int, int, int, int) {
	pOpen, pClose, sOpen, sClose, _ := opencodeTarget{}.locate2(raw, slug)
	return pOpen, pClose, sOpen, sClose
}

func (opencodeTarget) FilePath(path, slug string) string {
	return expandPath(path)
}

func (opencodeTarget) ReadFile(path, slug string) ([]byte, error) {
	return os.ReadFile((opencodeTarget{}).FilePath(path, slug))
}

func (opencodeTarget) Registered(path, slug string) ([]string, error) {
	raw, err := os.ReadFile(expandPath(path))
	if err != nil {
		return nil, err
	}
	_, _, sOpen, sClose := opencodeTarget{}.locate(string(raw), slug)
	if sOpen < 0 {
		return []string{}, nil
	}

	seg := lineComment.ReplaceAllString(string(raw[sOpen:sClose]), "")
	var block struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal([]byte(seg), &block); err != nil {
		return nil, fmt.Errorf("opencode provider block: %w", err)
	}
	ids := make([]string, 0, len(block.Models))
	for id := range block.Models {
		ids = append(ids, id)
	}
	sortStrings(ids)
	return ids, nil
}

func buildOpencodeModels(models []modelInfo) (string, []string) {
	var b strings.Builder
	b.WriteString("{\n")
	ids := make([]string, 0, len(models))
	for i, m := range models {
		comma := ","
		if i == len(models)-1 {
			comma = ""
		}
		ids = append(ids, m.ID)
		fmt.Fprintf(&b, "        \"%s\": {\n", m.ID)
		if m.Name != "" {
			fmt.Fprintf(&b, "          \"name\": \"%s\",\n", m.Name)
		}
		if m.ContextLength > 0 || m.MaxOutput > 0 {
			b.WriteString("          \"limit\": {\n")
			if m.ContextLength > 0 {
				fmt.Fprintf(&b, "            \"context\": %d,\n", m.ContextLength)
			}
			if m.MaxOutput > 0 {
				fmt.Fprintf(&b, "            \"output\": %d\n", m.MaxOutput)
			} else {
				b.WriteString(strings.TrimRight(b.String(), ",\n") + "\n")
			}
			b.WriteString("          },\n")
		}
		vision := hasImageInput(m)
		fmt.Fprintf(&b, "          \"attachment\": %v,\n", vision)
		fmt.Fprintf(&b, "          \"reasoning\": %v,\n", m.Reasoning)
		fmt.Fprintf(&b, "          \"tool_call\": %v,\n", m.ToolCall)
		b.WriteString("          \"capabilities\": {\n")
		fmt.Fprintf(&b, "            \"attachment\": %v,\n", vision)
		fmt.Fprintf(&b, "            \"reasoning\": %v,\n", m.Reasoning)
		b.WriteString("            \"toolcall\": true\n")
		b.WriteString("          }")
		if pricing := fxForModel(m); pricing != nil && pricing.Input != nil {
			b.WriteString(",\n")
			b.WriteString("          \"cost\": {\n")
			fmt.Fprintf(&b, "            \"input\": %s,\n", formatNumber(*pricing.Input))
			if pricing.Output != nil {
				fmt.Fprintf(&b, "            \"output\": %s\n", formatNumber(*pricing.Output))
			} else {
				b.WriteString(strings.TrimRight(b.String(), ",\n") + "\n")
			}
			b.WriteString("          }\n")
		} else {
			b.WriteString("\n")
		}
		b.WriteString("        }" + comma + "\n")
	}
	b.WriteString("      }")
	return b.String(), ids
}

func (opencodeTarget) Apply(req applyRequest) ([]string, error) {
	p := expandPath(req.Path)
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, fmt.Errorf("apply %s: %w", p, err)
	}
	text := string(raw)

	modelsJSON, ids := buildOpencodeModels(req.Models)

	// Write in the shape of whichever wrapper the file already uses.
	pOpen, pClose, sOpen, sClose, wrap := opencodeTarget{}.locate2(text, req.Slug)
	if wrap == ocWrapperNone || pOpen < 0 {
		return nil, fmt.Errorf("no \"provider\" or \"providers\" object found in %s", p)
	}

	if sOpen >= 0 {
		nb := buildOpencodeProviderBlockFor(wrap, req.Slug, req.Prov, req.Base, req.EnvVar, req.Models)
		text = text[:sOpen] + nb + text[sClose:]
	} else if wrap == ocWrapperPlural {
		nb := buildOpencodePluralProviderEntry(req.Slug, req.Prov, req.Base, req.EnvVar, req.Models)
		text = text[:pClose-1] + nb + text[pClose-1:]
	} else {
		nb := fmt.Sprintf("    %s: {\n      \"npm\": \"@ai-sdk/openai-compatible\",\n      \"name\": %s,\n      \"options\": {\n        \"baseURL\": %s,\n        \"apiKey\": %s\n      },\n      \"models\": %s\n    },\n",
			mustMarshal(req.Slug), mustMarshal(req.Prov), mustMarshal(strings.TrimRight(req.Base, "/")), mustMarshal("{env:"+req.EnvVar+"}"), indentJSON(modelsJSON, "      "))
		text = text[:pClose-1] + nb + text[pClose-1:]
	}

	if err := atomicWrite(p, []byte(text)); err != nil {
		return nil, err
	}
	return ids, nil
}

// buildOpencodeProviderBlockFor renders an existing provider block in the
// shape matching the file's wrapper: plural (current schema:
// env/package/settings + capabilities{tools,input,output,reasoning}) or
// singular (deprecated ProviderConfig: npm/options +
// attachment/reasoning/tool_call/capabilities{attachment,reasoning,toolcall}).
func buildOpencodeProviderBlockFor(w ocWrapper, slug, prov, base, envVar string, models []modelInfo) string {
	if w == ocWrapperPlural {
		return buildOpencodePluralBlock(slug, prov, base, envVar, models)
	}
	return buildOpencodeProviderBlock(slug, prov, base, envVar, models)
}

func buildOpencodePluralBlock(slug, prov, base, envVar string, models []modelInfo) string {
	var b strings.Builder
	b.WriteString("{\n")
	fmt.Fprintf(&b, "      \"name\": %s,\n", mustMarshal(prov))
	fmt.Fprintf(&b, "      \"env\": [%s],\n", mustMarshal(envVar))
	b.WriteString("      \"package\": \"@opencode/ai/providers/openai-compatible\",\n")
	b.WriteString("      \"settings\": {\n")
	fmt.Fprintf(&b, "        \"baseURL\": %s\n", mustMarshal(strings.TrimRight(base, "/")))
	b.WriteString("      },\n")
	b.WriteString("      \"models\": {\n")
	for i, m := range models {
		comma := ","
		if i == len(models)-1 {
			comma = ""
		}
		fmt.Fprintf(&b, "        %s: {\n", mustMarshal(m.ID))
		if m.Name != "" {
			fmt.Fprintf(&b, "          \"name\": %s,\n", mustMarshal(m.Name))
		}
		// capabilities first (matches real plural files; limit follows).
		b.WriteString("          \"capabilities\": {\n")
		fmt.Fprintf(&b, "            \"tools\": %v,\n", m.ToolCall)
		input := []string{"text"}
		output := []string{"text"}
		if m.Modalities != nil {
			if len(m.Modalities.Input) > 0 {
				input = m.Modalities.Input
			}
			if len(m.Modalities.Output) > 0 {
				output = m.Modalities.Output
			}
		}
		fmt.Fprintf(&b, "            \"input\": %s,\n", mustMarshal(input))
		fmt.Fprintf(&b, "            \"output\": %s,\n", mustMarshal(output))
		b.WriteString("            \"reasoning\": {")
		if m.Reasoning {
			b.WriteString("\n              \"supported\": true")
			if len(m.ReasoningLevels) > 0 {
				fmt.Fprintf(&b, ",\n              \"effort\": %s\n            ", mustMarshal(m.ReasoningLevels))
			} else {
				b.WriteString("\n            ")
			}
		} else {
			b.WriteString("\n              \"supported\": false\n            ")
		}
		b.WriteString("}\n")
		b.WriteString("          }\n")
		if m.ContextLength > 0 || m.MaxOutput > 0 {
			b.WriteString("          ,\n          \"limit\": {\n")
			if m.ContextLength > 0 {
				fmt.Fprintf(&b, "            \"context\": %d,\n", m.ContextLength)
			}
			if m.MaxOutput > 0 {
				fmt.Fprintf(&b, "            \"output\": %d\n", m.MaxOutput)
			} else {
				b.WriteString(strings.TrimRight(b.String(), ",\n") + "\n")
			}
			b.WriteString("          }\n")
		} else {
			// No limit: drop the trailing comma added after capabilities.
			s := strings.TrimRight(b.String(), ",\n")
			b.Reset()
			b.WriteString(s + "\n")
		}
		if pricing := fxForModel(m); pricing != nil && pricing.Input != nil {
			// Plural cost tiers are an array; keep a single-object tier.
			b.WriteString("          ,\n          \"cost\": [{\n")
			fmt.Fprintf(&b, "            \"input\": %s", formatNumber(*pricing.Input))
			if pricing.Output != nil {
				fmt.Fprintf(&b, ", \"output\": %s", formatNumber(*pricing.Output))
			}
			b.WriteString(" }]\n")
		}
		b.WriteString("        }" + comma + "\n")
	}
	b.WriteString("      }\n")
	b.WriteString("    }")
	return b.String()
}

// buildOpencodePluralProviderEntry renders a brand-new provider entry for a
// plural file, with the trailing comma the insert-before-close splice needs.
func buildOpencodePluralProviderEntry(slug, prov, base, envVar string, models []modelInfo) string {
	block := buildOpencodePluralBlock(slug, prov, base, envVar, models)
	// block starts at the inner "{" (no leading indent/key); re-wrap it as
	// `<slug>: { ... },` at providers-object indent.
	inner := strings.TrimPrefix(block, "{\n")
	inner = strings.TrimSuffix(inner, "    }")
	return fmt.Sprintf("    %s: {\n%s    },\n", mustMarshal(slug), inner)
}

func buildOpencodeProviderBlock(slug, prov, base, envVar string, models []modelInfo) string {
	var b strings.Builder
	b.WriteString("{\n")
	fmt.Fprintf(&b, "      \"npm\": \"@ai-sdk/openai-compatible\",\n")
	fmt.Fprintf(&b, "      \"name\": %s,\n", mustMarshal(prov))
	b.WriteString("      \"options\": {\n")
	if base != "" {
		fmt.Fprintf(&b, "        \"baseURL\": %s,\n", mustMarshal(strings.TrimRight(base, "/")))
	}
	fmt.Fprintf(&b, "        \"apiKey\": %s\n", mustMarshal("{env:"+envVar+"}"))
	b.WriteString("      },\n")
	b.WriteString("      \"models\": {\n")
	for i, m := range models {
		comma := ","
		if i == len(models)-1 {
			comma = ""
		}
		fmt.Fprintf(&b, "        %s: {\n", mustMarshal(m.ID))
		if m.Name != "" {
			fmt.Fprintf(&b, "          \"name\": %s,\n", mustMarshal(m.Name))
		}
		if m.ContextLength > 0 || m.MaxOutput > 0 {
			b.WriteString("          \"limit\": {\n")
			if m.ContextLength > 0 {
				fmt.Fprintf(&b, "            \"context\": %d,\n", m.ContextLength)
			}
			if m.MaxOutput > 0 {
				fmt.Fprintf(&b, "            \"output\": %d\n", m.MaxOutput)
			} else {
				b.WriteString(strings.TrimRight(b.String(), ",\n") + "\n")
			}
			b.WriteString("          },\n")
		}
		vision := hasImageInput(m)
		fmt.Fprintf(&b, "          \"attachment\": %v,\n", vision)
		fmt.Fprintf(&b, "          \"reasoning\": %v,\n", m.Reasoning)
		fmt.Fprintf(&b, "          \"tool_call\": %v,\n", m.ToolCall)
		b.WriteString("          \"capabilities\": {\n")
		fmt.Fprintf(&b, "            \"attachment\": %v,\n", vision)
		fmt.Fprintf(&b, "            \"reasoning\": %v,\n", m.Reasoning)
		b.WriteString("            \"toolcall\": true\n")
		b.WriteString("          }")
		if pricing := fxForModel(m); pricing != nil && pricing.Input != nil {
			b.WriteString(",\n")
			b.WriteString("          \"cost\": {\n")
			fmt.Fprintf(&b, "            \"input\": %s,\n", formatNumber(*pricing.Input))
			if pricing.Output != nil {
				fmt.Fprintf(&b, "            \"output\": %s\n", formatNumber(*pricing.Output))
			} else {
				b.WriteString(strings.TrimRight(b.String(), ",\n") + "\n")
			}
			b.WriteString("          }\n")
		} else {
			b.WriteString("\n")
		}
		b.WriteString("        }" + comma + "\n")
	}
	b.WriteString("      }\n")
	b.WriteString("    }")
	return b.String()
}

func indentJSON(raw string, base string) string {
	var indented bytes.Buffer
	if err := json.Indent(&indented, []byte(raw), base, "  "); err != nil {
		return raw
	}
	return indented.String()
}

func sortStrings(ss []string) {
	slices.Sort(ss)
}
