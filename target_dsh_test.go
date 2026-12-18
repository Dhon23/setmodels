package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func kenariLikeModels() []modelInfo {
	mk := func(id string, inputs []string, levels []string) modelInfo {
		m := modelInfo{ID: id, ContextLength: 1000000, MaxOutput: 128000, Reasoning: true, ReasoningLevels: levels}
		m.Modalities = &struct {
			Input  []string `json:"input,omitempty"`
			Output []string `json:"output,omitempty"`
		}{Input: inputs}
		return m
	}
	return []modelInfo{
		mk("deepseek-v4-1-flash-1214", []string{"text", "image", "file"}, []string{"none", "low", "high", "max"}),
		mk("glm-5-3", []string{"text", "file"}, []string{"low", "high", "max"}),
		mk("glm-5-3-flash", []string{"text", "image", "video", "file"}, []string{"low", "high", "max"}),
		mk("muse-ember-1-1", []string{"text", "image", "pdf", "file"}, []string{"minimal", "low", "medium", "high", "xhigh", "max"}),
		mk("audio-only", []string{"audio"}, nil),
	}
}

var dshForbidden = []string{"- file", "- video", "- pdf", "- audio", "none:"}

func TestDSHLinesOnlyDSHSchemaValues(t *testing.T) {
	t.Parallel()
	lines := strings.Join(buildDSHModelLines(kenariLikeModels()), "\n")
	for _, bad := range dshForbidden {
		if strings.Contains(lines, bad) {
			t.Errorf("dsh model lines contain %q (DSH schema rejects it):\n%s", bad, lines)
		}
	}
	for _, want := range []string{"- text", "- image", "minimal: minimal", "xhigh: xhigh"} {
		if !strings.Contains(lines, want) {
			t.Errorf("dsh model lines missing %q:\n%s", want, lines)
		}
	}
}

func TestDSHRenderOnlyDSHSchemaValues(t *testing.T) {
	t.Parallel()
	out := renderDSH("Kenari", "https://kenari.id/v1", kenariLikeModels(), "KENARI_ID_API_KEY")
	for _, bad := range dshForbidden {
		if strings.Contains(out, bad) {
			t.Errorf("renderDSH output contains %q:\n%s", bad, out)
		}
	}
}

func TestDSHRegisteredWithJSibling(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "cordis.patch.yml")
	content := "- id: other-plugin\n" +
		"  config:\n" +
		"    cwd: !!js process.cwd()\n" +
		"- id: llm-pi-ai\n" +
		"  config:\n" +
		"    providers:\n" +
		"      kenari-id:\n" +
		"        models:\n" +
		"        - id: m1\n" +
		"        - id: m2\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	ids, err := dshTarget{}.Registered(path, "kenari-id")
	if err != nil {
		t.Fatalf("Registered: %v", err)
	}
	if len(ids) != 2 || ids[0] != "m1" || ids[1] != "m2" {
		t.Fatalf("Registered = %v, want [m1 m2]", ids)
	}
}
