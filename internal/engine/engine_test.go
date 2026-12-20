package engine

import (
	"context"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLineBoundaries(t *testing.T) {
	for text, want := range map[string]int{"": 0, "\n": 1, "a\nb": 2, "a\r\n\r\n": 2, "a\nb\n": 2, "a\x00b": 0} {
		n, err := lines(strings.NewReader(text), make([]byte, 1))
		if err != nil || n != want {
			t.Fatal(text, n, want)
		}
	}
}
func TestScanBoundariesAndRecovery(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, folder := range []string{"node_modules", ".git", "vendor", "artifacts"} {
		dir := filepath.Join(root, folder)
		os.MkdirAll(dir, 0755)
		os.WriteFile(filepath.Join(dir, "long"), []byte(strings.Repeat("\n", 500)), 0644)
	}
	os.Symlink(root, filepath.Join(root, "cycle"))
	ctx := context.Background()
	e, err := New(ctx, policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	q := Query{Params: policy.Params{Root: root, Draft: []byte(`{"schemaVersion":1,"exclude":["artifacts/**"]}`)}}
	for _, n := range []int{400, 401} {
		if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte(strings.Repeat("\n", n-1)+"x"), 0644); err != nil {
			t.Fatal(err)
		}
		r, err := e.Scan(ctx, q, nil)
		if err != nil || r.ExitCode != n-400 || len(r.Findings) != n-400 {
			t.Fatal(err, r)
		}
		if n == 401 && (r.Findings[0].Path != "sample.txt" || !strings.Contains(r.Findings[0].Message, "401") || !strings.Contains(r.Findings[0].Message, "400")) {
			t.Fatal(r)
		}
	}
	e.Store.Catalog[1].Module = nil
	q.Draft = []byte(`{"schemaVersion":1,"exclude":["artifacts/**"],"rules":{"max-folder-files":{"enabled":true}}}`)
	r, err := e.Scan(ctx, q, nil)
	if err != nil || r.ExitCode != 2 || len(r.Findings) != 1 || len(r.Coverage) != 1 {
		t.Fatal(err, r)
	}
}
