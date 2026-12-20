package engine

import (
	"testing"
	"testing/fstest"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestPortableContentAndCounts(t *testing.T) {
	files := fstest.MapFS{
		".gitignore": {Data: []byte("ignored.go")},
		"ignored.go": {Data: []byte("ignored")},
		"binary.go":  {Data: []byte{0, 1}},
		"main.go":    {Data: []byte("package main\n// TODO")},
		"other.ts":   {Data: []byte("other")},
	}
	r := catalog.Rule{
		ID: "example", InterfaceVersion: 1, DefaultSeverity: "warning",
		Facts: []string{"file.content", "file.lines"},
		Schema: map[string]any{"type": "object", "properties": map[string]any{
			"useGitignore": map[string]any{"type": "boolean", "default": true},
		}},
	}
	got, err := PrepareFS(t.Context(), files, r, map[string]any{"include": []any{"**/*.go"}})
	if err != nil || got.Version != 1 || len(got.Files) != 2 || got.Files[0].Content != "" ||
		got.Files[1].Content != "package main\n// TODO" || got.Files[1].Lines != 2 {
		t.Fatal(got, err)
	}
	r.Facts = []string{"files"}
	got, err = PrepareFS(t.Context(), files, r, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got.Files {
		if f.Content != "" || f.Lines != 0 {
			t.Fatal("unexpected content", f)
		}
	}
	if _, err := PrepareFS(t.Context(), files, r, map[string]any{"useGitignore": "invalid"}); err == nil {
		t.Fatal("accepted invalid options")
	}
}

func TestPluginOutputBoundaries(t *testing.T) {
	for _, name := range []string{"../secret", "/etc/passwd", "C:/root", "..\\escape", "x\ny"} {
		if err := validateOutput(sdk.Output{Findings: []sdk.Finding{{Path: name}}}); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	yes := true
	out := sdk.Output{Findings: []sdk.Finding{{Path: "ok.go", CanReviewSplit: &yes}}}
	if err := validateOutput(out); err != nil || out.Findings[0].CanReviewSplit != nil {
		t.Fatal(err, out)
	}
}
