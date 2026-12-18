package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAtomicWriteRoundTripAndBackup(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")
	if err := atomicWrite(path, []byte("v1\n")); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v1\n" {
		t.Fatalf("data = %q, want v1", data)
	}
	if err := atomicWrite(path, []byte("v2\n")); err != nil {
		t.Fatal(err)
	}
	backup, err := manualBackup(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(backup, path+".bak-") {
		t.Errorf("backup = %q, want %s.bak-*", backup, path)
	}
	info, err := os.Stat(backup)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("backup mode = %v, want 0600", info.Mode().Perm())
	}
	bdata, err := os.ReadFile(backup)
	if err != nil {
		t.Fatal(err)
	}
	if string(bdata) != "v2\n" {
		t.Errorf("backup content = %q, want v2", bdata)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".setmodels-") {
			t.Errorf("temp file leaked: %s", e.Name())
		}
	}
}

func TestManualBackupMissingFileErrors(t *testing.T) {
	t.Parallel()
	if _, err := manualBackup(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("backup of missing file succeeded, want error")
	}
}

func TestExpandPath(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home dir")
	}
	if got, want := expandPath("~/x/y.json"), filepath.Join(home, "x/y.json"); got != want {
		t.Errorf("expandPath = %q, want %q", got, want)
	}
	if got := expandPath("/abs/p.json"); got != "/abs/p.json" {
		t.Errorf("absolute path changed: %q", got)
	}
	if got := expandPath("rel/p.json"); got != "rel/p.json" {
		t.Errorf("relative path changed: %q", got)
	}
}

func TestClampLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		v, lo, hi, want int
	}{
		{name: "below lo", v: 0, lo: 1, hi: 0, want: 1},
		{name: "at lo", v: 1, lo: 1, hi: 0, want: 1},
		{name: "middle", v: 5, lo: 1, hi: 10, want: 5},
		{name: "above hi", v: 99, lo: 1, hi: 10, want: 10},
		{name: "no hi", v: 99, lo: 1, hi: 0, want: 99},
		{name: "negative lo", v: -3, lo: -5, hi: 5, want: -3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := clampLimit(tc.v, tc.lo, tc.hi); got != tc.want {
				t.Errorf("clampLimit(%d,%d,%d) = %d, want %d", tc.v, tc.lo, tc.hi, got, tc.want)
			}
		})
	}
}

func TestFormatNumberAndQuoteJoin(t *testing.T) {
	t.Parallel()
	if got := formatNumber(1.5); got != "1.5" {
		t.Errorf("formatNumber(1.5) = %q", got)
	}
	if got := formatNumber(2); got != "2" {
		t.Errorf("formatNumber(2) = %q", got)
	}
	if got := quoteJoin([]string{"a", "b"}); got != `"a", "b"` {
		t.Errorf("quoteJoin = %q", got)
	}
	if got := quoteJoin(nil); got != "" {
		t.Errorf("quoteJoin(nil) = %q, want empty", got)
	}
	if got := slug("My Provider!"); got != "my-provider" {
		t.Errorf("slug = %q, want my-provider", got)
	}
	if got := slug(""); got != "custom" {
		t.Errorf("slug empty = %q, want custom", got)
	}
}
