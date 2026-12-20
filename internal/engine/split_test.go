package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestSplitRequiresAllImmediateFilesInScope(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err = os.Mkdir(filepath.Join(root, "lib"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/split\n")
	write("lib/a.go", "package lib\nfunc A() int { return 0 }\n")
	for i := range 21 {
		write(fmt.Sprintf("lib/v%d.go", i), fmt.Sprintf("package lib\nfunc V%d() int { return %d }\n", i, i))
	}
	e, err := New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	for _, tc := range []struct {
		name, exclude, include string
		count                  int
		review                 bool
	}{
		{"all", "[]", "lib/*.go", 22, true},
		{"excluded", `["lib/a.go"]`, "lib/*.go", 21, false},
		{"rule filter", "[]", "lib/v*.go", 21, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			draft := fmt.Sprintf(`{"schemaVersion":1,"exclude":%s,"rules":{"max-folder-files":{"enabled":true,"options":{"maxFiles":20,"include":[%q]}}}}`, tc.exclude, tc.include)
			report, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(draft)}}, nil)
			if err != nil || len(report.Findings) != 1 || report.ExitCode == 2 {
				t.Fatal(err, report)
			}
			f := report.Findings[0]
			if f.Path != "lib" || !strings.Contains(f.Message, fmt.Sprintf("%d immediate files", tc.count)) ||
				f.CanReviewSplit == nil || *f.CanReviewSplit != tc.review {
				t.Fatalf("%s, expected %d files and review=%v", f.Message, tc.count, tc.review)
			}
		})
	}
}
