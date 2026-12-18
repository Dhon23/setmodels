package main

import (
	"strings"
	"testing"
)

func TestFormatJSONPrettyPrints(t *testing.T) {
	t.Parallel()
	out, err := formatConfigText("goose", []byte(`{"b":1,"a":[1,2]}`))
	if err != nil {
		t.Fatalf("format goose: %v", err)
	}
	want := "{\n  \"b\": 1,\n  \"a\": [\n    1,\n    2\n  ]\n}\n"
	if out != want {
		t.Fatalf("formatted =\n%q\nwant:\n%q", out, want)
	}
}

func TestFormatJSONCRestripsCommentsAndTrailingCommas(t *testing.T) {
	t.Parallel()
	in := "{\n  // note\n  \"a\": 1,\n  \"b\": {\n    \"c\": 2,\n  },\n}\n"
	out, err := formatConfigText("opencode", []byte(in))
	if err != nil {
		t.Fatalf("format opencode: %v", err)
	}
	if !strings.Contains(out, "// note") {
		t.Fatalf("comment lost:\n%s", out)
	}

	out2, err := formatConfigText("opencode", []byte(out))
	if err != nil {
		t.Fatalf("reformat: %v", err)
	}
	if out2 != out {
		t.Fatalf("not idempotent:\nfirst:\n%s\nsecond:\n%s", out, out2)
	}
	if strings.Count(out, "// note") != 1 {
		t.Fatalf("comment duplicated:\n%s", out)
	}
}

func TestFormatYAMLPreservesJSTagsAndOrder(t *testing.T) {
	t.Parallel()
	in := "- id: x\n  config:\n    cwd: !!js process.cwd()\n    models:\n    - id: m1\n"
	out, err := formatConfigText("dsh", []byte(in))
	if err != nil {
		t.Fatalf("format dsh: %v", err)
	}

	if !strings.Contains(out, "!!js") || !strings.Contains(out, "process.cwd()") {
		t.Fatalf("!!js tag lost:\n%s", out)
	}
	if !strings.Contains(out, "- id: m1") {
		t.Fatalf("model entry mangled:\n%s", out)
	}
}

func TestFormatUnknownToolReturnsRaw(t *testing.T) {
	t.Parallel()
	out, err := formatConfigText("nope", []byte("raw"))
	if err != nil {
		t.Fatalf("unknown tool: %v", err)
	}
	if out != "raw" {
		t.Fatalf("out = %q, want raw passthrough", out)
	}
}

func TestFormatYAMLCustomTagsAnchorsComments(t *testing.T) {
	t.Parallel()
	in := "# top comment\n" +
		"- id: llm-pi-ai\n" +
		"  config:\n" +
		"    cwd: !!js process.cwd()\n" +
		"    fn: !!js (ctx) => ctx\n" +
		"    list: !!js [1, 2]\n" +
		"    base: &base\n" +
		"      host: example.com # inline comment\n" +
		"    copy: *base\n" +
		"    quoted: \"yes\"\n" +
		"    models:\n" +
		"    - id: m1\n"
	out, err := formatConfigText("dsh", []byte(in))
	if err != nil {
		t.Fatalf("format dsh: %v", err)
	}
	for _, want := range []string{"!!js", "process.cwd()", "&base", "*base", "- id: m1", "host: example.com"} {
		if !strings.Contains(out, want) {
			t.Errorf("formatted output missing %q:\n%s", want, out)
		}
	}

	cwd := strings.Index(out, "cwd:")
	fn := strings.Index(out, "fn:")
	models := strings.Index(out, "models:")
	if cwd < 0 || cwd >= fn || fn >= models {
		t.Errorf("key order changed (cwd@%d fn@%d models@%d):\n%s", cwd, fn, models, out)
	}
}
