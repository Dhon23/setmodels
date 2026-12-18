package main

import (
	"fmt"
	"strings"
)

func renderOpencode(prov, base string, models []modelInfo, envVar string) string {
	s := slug(prov)
	var b strings.Builder
	fmt.Fprintf(&b, "// OpenCode — %s\n", prov)
	fmt.Fprintf(&b, "// merge the \"provider\" block into ~/.config/opencode/opencode.jsonc\n")
	fmt.Fprintf(&b, "// export %s=... first\n", envVar)
	b.WriteString("{\n")
	b.WriteString("  \"$schema\": \"https://opencode.ai/config.json\",\n")
	b.WriteString("  \"provider\": {\n")
	fmt.Fprintf(&b, "    %s: {\n", mustMarshal(s))
	fmt.Fprintf(&b, "      \"name\": %s,\n", mustMarshal(prov))
	fmt.Fprintf(&b, "      \"env\": [%s],\n", mustMarshal(envVar))
	b.WriteString("      \"package\": \"@opencode/ai/providers/openai-compatible\",\n")
	b.WriteString("      \"settings\": {\n")
	if base != "" {
		fmt.Fprintf(&b, "        \"baseURL\": \"%s\",\n", base)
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
				out := strings.TrimRight(b.String(), ",\n")
				b.Reset()
				b.WriteString(out)
				b.WriteString("\n")
			}
			b.WriteString("          },\n")
		}

		toolcall := m.ToolCall
		reasoning := m.Reasoning
		vision := false
		var input []string
		if m.Modalities != nil {
			input = m.Modalities.Input
			for _, in := range input {
				if in == "image" {
					vision = true
				}
			}
		}
		b.WriteString("          \"capabilities\": {\n")
		fmt.Fprintf(&b, "            \"tools\": %v,\n", toolcall)
		fmt.Fprintf(&b, "            \"input\": %s,\n", mustMarshal(input))
		b.WriteString("            \"output\": [\"text\"],\n")
		b.WriteString("            \"reasoning\": ")
		if reasoning {
			if len(m.ReasoningLevels) > 0 {
				fmt.Fprintf(&b, "{ \"supported\": true, \"effort\": %s }", mustMarshal(m.ReasoningLevels))
			} else {
				b.WriteString("{ \"supported\": true }")
			}
		} else {
			b.WriteString("{ \"supported\": false }")
		}
		b.WriteString("\n          },\n")

		fmt.Fprintf(&b, "          \"attachment\": %v,\n", vision)

		if pricing := fxForModel(m); pricing != nil && pricing.Input != nil {
			b.WriteString("          \"cost\": {\n")
			fmt.Fprintf(&b, "            \"input\": %s,\n", formatNumber(*pricing.Input))
			if pricing.Output != nil {
				fmt.Fprintf(&b, "            \"output\": %s\n", formatNumber(*pricing.Output))
			} else {
				out := strings.TrimRight(b.String(), ",\n")
				b.Reset()
				b.WriteString(out)
				b.WriteString("\n")
			}
			b.WriteString("          }\n")
		}
		out := strings.TrimRight(b.String(), ",\n")
		b.Reset()
		b.WriteString(out)
		b.WriteString("\n        }")
		b.WriteString(comma)
		b.WriteString("\n")
	}
	b.WriteString("      }\n")
	b.WriteString("    }\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}
