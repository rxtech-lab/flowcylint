package wasm

import (
	"testing"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestSameIDDifferentModules(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	host, err := New(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer host.Close()
	input := sdk.Input{Files: []sdk.File{{Path: "test.go", Lines: 2}}, Options: map[string]any{"maxLines": 1, "maxFiles": 2}}
	for _, rule := range rules {
		if rule.ID != "max-file-lines" && rule.ID != "max-folder-files" {
			continue
		}
		result, err := host.Call(t.Context(), "shared", rule.Module, input)
		if err != nil || (len(result.Findings) == 1) != (rule.ID == "max-file-lines") {
			t.Fatalf("%s: %v %v", rule.ID, result, err)
		}
	}
}
