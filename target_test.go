package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetReadFileUsesResolvedPaths(t *testing.T) {
	dir := t.TempDir()
	goosePath := filepath.Join(dir, "kenari-id.json")
	if err := os.WriteFile(goosePath, []byte(`{"name":"kenari-id"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := gooseTarget{}.ReadFile(filepath.Join(dir, "<id>.json"), "kenari-id")
	if err != nil {
		t.Fatalf("goose ReadFile: %v", err)
	}
	if string(got) != `{"name":"kenari-id"}` {
		t.Fatalf("goose ReadFile = %q", got)
	}

	for _, tc := range []struct {
		name    string
		target  configTarget
		content string
	}{
		{name: "dsh", target: dshTarget{}, content: "- id: llm-pi-ai\n"},
		{name: "opencode", target: opencodeTarget{}, content: "{}\n"},
	} {
		p := filepath.Join(dir, tc.name+".config")
		if err := os.WriteFile(p, []byte(tc.content), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := tc.target.ReadFile(p, "kenari-id")
		if err != nil {
			t.Fatalf("%s ReadFile: %v", tc.name, err)
		}
		if string(got) != tc.content {
			t.Fatalf("%s ReadFile = %q, want %q", tc.name, got, tc.content)
		}
	}
}

func TestHandleFileReturnsResolvedGooseFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kenari-id.json")
	if err := os.WriteFile(path, []byte("{\"real\":true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/file", strings.NewReader(
		`{"tool":"goose","path":"`+filepath.Join(dir, "<id>.json")+`","slug":"kenari-id"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	handleFile(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"content":"{\"real\":true}\n"`) {
		t.Fatalf("unexpected body: %s", body)
	}
	if !strings.Contains(body, `"path":"`+path+`"`) {
		t.Fatalf("resolved path missing from body: %s", body)
	}
}
