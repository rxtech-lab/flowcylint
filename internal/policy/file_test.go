package policy

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	catalog "github.com/rxtech-lab/flowcylint"
)

func write(t *testing.T, path, value string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPolicyFormats(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := Store{rules, t.TempDir()}
	q := Params{Root: t.TempDir(), Scope: "global", Revision: "absent",
		Draft: []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"options":{"maxLines":33}}}}`)}
	if _, err = s.Save(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(s.ConfigDir, "flowcylint", "config.yaml")); err != nil || !bytes.Contains(data, []byte("maxLines: 33")) {
		t.Fatal(string(data), err)
	}

	for _, ext := range []string{"yaml", "yml", "json"} {
		t.Run(ext, func(t *testing.T) {
			q := Params{Root: t.TempDir()}
			input := "# local settings\nschemaVersion: 1\nrules:\n  max-file-lines:\n    enabled: false\n"
			if ext == "json" {
				input = `{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false}}}`
			}
			file := filepath.Join(q.Root, ".flowcycode", "lint."+ext)
			write(t, file, input)
			p, err := s.Resolve(q)
			if err != nil {
				t.Fatal(err)
			}
			v := p.Effective["max-file-lines"]
			if v.Enabled || v.Options["maxLines"] != float64(33) || !json.Valid(p.Document) {
				t.Fatal(v, string(p.Document))
			}
			q.Revision, q.Draft = p.Revision, []byte(`{"schemaVersion":1,"afterTurn":true}`)
			p, err = s.Save(t.Context(), q)
			if err != nil || !p.AfterTurn || !p.Effective["max-file-lines"].Enabled {
				t.Fatal("failed to inherit global value", err)
			}
			data, err := os.ReadFile(file)
			if err != nil || json.Valid(data) != (ext == "json") || !bytes.Contains(data, []byte("afterTurn")) {
				t.Fatal(string(data), err)
			}
		})
	}

	t.Run("ignores rxcode dir", func(t *testing.T) {
		q := Params{Root: t.TempDir()}
		write(t, filepath.Join(q.Root, ".rxcode", "lint.yaml"), "schemaVersion: 1\nrules:\n  max-file-lines:\n    enabled: false\n")
		p, err := s.Resolve(q)
		if err != nil {
			t.Fatal(err)
		}
		if p.Revision != "absent" || !p.Effective["max-file-lines"].Enabled {
			t.Fatalf("unexpectedly loaded .rxcode policy: revision=%s enabled=%v", p.Revision, p.Effective["max-file-lines"].Enabled)
		}
	})
}

func TestPolicyFileConflicts(t *testing.T) {
	s := Store{ConfigDir: t.TempDir()}
	q := Params{Root: t.TempDir()}
	yamlFile := s.path(q.Root, q.Scope)
	ymlFile := strings.TrimSuffix(yamlFile, "yaml") + "yml"
	input := "schemaVersion: 1\n"
	write(t, yamlFile, input)
	p, err := s.Resolve(q)
	if err != nil {
		t.Fatal(err)
	}
	q.Revision, q.Draft = p.Revision, []byte(`{"schemaVersion":1,"afterTurn":true}`)
	write(t, yamlFile, input+"# edited\n")
	if _, err = s.Save(t.Context(), q); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("missed comment edit: %v", err)
	}
	write(t, ymlFile, input)
	if _, err = s.Save(t.Context(), q); err == nil || !strings.Contains(err.Error(), "conflicting policy files") {
		t.Fatalf("ambiguous policy: %v", err)
	}
	if err = os.Remove(yamlFile); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Save(t.Context(), q); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Fatalf("missed a file rename: %v", err)
	}
}

func TestInvalidPolicyYAML(t *testing.T) {
	s := Store{ConfigDir: t.TempDir()}
	q := Params{Root: t.TempDir()}
	for _, input := range []string{
		"schemaVersion: 1\nextra: false",
		"schemaVersion: 1\nschemaVersion: 1",
		"schemaVersion: 1\n---\nschemaVersion: 1",
		"schemaVersion: 1\nafterTurn: 'true'",
	} {
		write(t, s.path(q.Root, q.Scope), input)
		if _, err := s.Resolve(q); err == nil {
			t.Errorf("accepted invalid policy %q", input)
		}
	}
}
