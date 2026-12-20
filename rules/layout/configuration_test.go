package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rxtech-lab/flowcylint/internal/adapters/code"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestRequiredConfiguration(t *testing.T) {
	in := sdk.Input{Files: []sdk.File{{Path: "config.json"}}, Options: map[string]any{
		"requiredKeys": []any{map[string]any{"path": "config.json", "keys": []any{"db.host", "mode"}}},
	}}
	for _, tc := range []struct {
		body               string
		findings, coverage int
	}{
		{`{"db":{"host":"secret.test"},"mode":null}`, 0, 0},
		{`{"mode":"secret.test"}`, 1, 0},
		{`{"db":`, 0, 1},
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(tc.body), 0644); err != nil {
			t.Fatal(err)
		}
		raw, err := code.Configuration(t.Context(), dir, in)
		if err != nil || bytes.Contains(raw, []byte("secret.test")) {
			t.Fatal(err, string(raw))
		}
		in.Facts = raw
		got := check(in)
		if len(got.Findings) != tc.findings || len(got.Coverage) != tc.coverage {
			t.Fatal(tc, got)
		}
	}
}
