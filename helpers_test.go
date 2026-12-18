package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func writeTestFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

func readTestFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}

func FuzzFormatJSONCNoPanic(f *testing.F) {
	f.Add("{\"a\":1, /* x */ \"b\":2,}\n")
	f.Add("not json at all")
	f.Add("")
	f.Add("\"unterminated")
	f.Add("{\"a\":\"/* not a comment */\"}")
	f.Add("/ *0")
	f.Add("{{{{{{{{0")
	f.Fuzz(func(t *testing.T, s string) {
		out := formatJSONC(s)
		if strings.Contains(s, "\"/*") && !strings.Contains(out, "\"/*") {
			t.Fatalf("string contents mangled: %q -> %q", s, out)
		}
	})
}

func FuzzOrderedRewriteNoPanic(f *testing.F) {
	f.Add("{\"name\":\"x\",\"models\":[]}")
	f.Add("{}")
	f.Add("not json")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		out, err := orderedRewrite([]byte(s), replacementsForFuzz())
		if err == nil && len(out) == 0 {
			t.Fatal("empty output with nil error")
		}
	})
}

func replacementsForFuzz() map[string]json.RawMessage {
	return map[string]json.RawMessage{
		"name":   json.RawMessage(`"x"`),
		"models": json.RawMessage(`[]`),
	}
}
