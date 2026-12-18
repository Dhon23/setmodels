package main

import (
	"fmt"
	"strings"
)

func renderDSH(prov, base string, models []modelInfo, envVar string) string {
	s := slug(prov)
	var b strings.Builder
	fmt.Fprintf(&b, "# DSH — %s\n", prov)
	fmt.Fprintf(&b, "# patch for ~/.dsh/profiles/<profile>/cordis.patch.yml\n")
	fmt.Fprintf(&b, "# export %s=... first\n\n", envVar)
	b.WriteString("- id: llm-pi-ai\n")
	b.WriteString("  config:\n")
	b.WriteString("    providers:\n")
	fmt.Fprintf(&b, "      %s:\n", s)
	fmt.Fprintf(&b, "        displayName: %s\n", prov)
	fmt.Fprintf(&b, "        apiKeyEnv: %s\n", envVar)
	b.WriteString("        api: openai-completions\n")
	if base != "" {
		fmt.Fprintf(&b, "        baseURL: %s\n", base)
	}
	b.WriteString("        models:\n")
	for _, m := range models {
		fmt.Fprintf(&b, "          - id: %s\n", m.ID)

		fmt.Fprintf(&b, "            name: %s\n", m.ID)
		if m.ContextLength > 0 {
			fmt.Fprintf(&b, "            contextWindow: %d\n", m.ContextLength)
		}
		if m.MaxOutput > 0 {
			fmt.Fprintf(&b, "            maxTokens: %d\n", m.MaxOutput)
		}

		b.WriteString("            input:\n")
		for _, in := range dshInputModalities(m) {
			fmt.Fprintf(&b, "              - %s\n", in)
		}

		if m.Reasoning {
			b.WriteString("            reasoningEfforts:\n")
			for _, lvl := range dshReasoningLevels(m) {
				fmt.Fprintf(&b, "              %s: %s\n", lvl, lvl)
			}
		} else {
			b.WriteString("            reasoningEfforts: false\n")
		}
	}
	b.WriteString("        retryPolicy:\n")
	b.WriteString("          mode: normal\n")
	b.WriteString("          maxRetries: 5\n")
	b.WriteString("          backoff:\n")
	b.WriteString("            initialDelayMs: 500\n")
	b.WriteString("            maxDelayMs: 10000\n")
	b.WriteString("            jitterRatio: 0.1\n\n")
	b.WriteString("# What a new agent starts on when nothing else selects a model.\n")
	b.WriteString("- id: agent-default-model\n")
	b.WriteString("  config:\n")
	fmt.Fprintf(&b, "    provider: %s\n", s)
	fmt.Fprintf(&b, "    model: %s\n", models[0].ID)
	return b.String()
}
