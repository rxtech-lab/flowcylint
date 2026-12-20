package main

import (
	"fmt"
	"strings"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestThreshold(t *testing.T) {
	in := sdk.Input{Options: map[string]any{"maxFiles": float64(20)}}
	for i := 0; i < 20; i++ {
		in.Files = append(in.Files, sdk.File{Path: fmt.Sprintf("src/file%d.go", i)})
	}
	in.Files = append(in.Files, sdk.File{Path: "src/nested/a.go"})
	if got := check(in); len(got.Findings) != 0 {
		t.Fatal(got)
	}
	in.Files = append(in.Files, sdk.File{Path: "src/added.go"})
	got := check(in)
	if len(got.Findings) != 1 || got.Findings[0].Path != "src" || !strings.Contains(got.Findings[0].Message, "21 immediate files (limit 20)") {
		t.Fatal(got)
	}
}
