package main

import (
	"encoding/json"
	"strings"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestSelection(t *testing.T) {
	facts, _ := json.Marshal(sdk.Output{
		Findings: []sdk.Finding{{Rule: "ruff/F401", Message: "unused import"}, {Rule: "eslint/no-debugger", Message: "debugger"}},
		Coverage: []sdk.Coverage{{Status: "unresolved", Message: "SwiftLint unavailable"}},
	})
	in := sdk.Input{Facts: facts, Options: map[string]any{"checks": []any{"ruff/*"}}}
	got := check(in)
	if len(got.Findings) != 1 || !strings.Contains(got.Findings[0].Message, "ruff/F401") || len(got.Coverage) != 1 {
		t.Fatal(got)
	}
}
