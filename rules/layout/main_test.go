package main

import (
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"testing"
)

func TestTrees(t *testing.T) {
	in := sdk.Input{
		Dirs:    []string{".", "src", "src/lib", "src/lib/sub"},
		Files:   []sdk.File{{Path: "README.md"}, {Path: "src/lib/sub/a.go"}},
		Options: map[string]any{"requiredFiles": []any{"README.md", "src/**/*.go"}, "allowedTrees": []any{"README.md", "src/lib"}},
	}
	if got := check(in); len(got.Findings) != 0 {
		t.Fatal(got)
	}
	in.Files = []sdk.File{{Path: "src/lib/a.go"}, {Path: "src/lib2/b.go"}}
	in.Dirs = append(in.Dirs, "bad")
	if got := check(in); len(got.Findings) != 3 {
		t.Fatal(got)
	}
}
