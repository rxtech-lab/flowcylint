package main

import (
	"encoding/json"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestFiltersKeepUnresolvedCoverage(t *testing.T) {
	facts, err := json.Marshal(sdk.Output{
		Findings: []sdk.Finding{
			{Rule: "F401", Severity: "warning", Message: "unused import"},
			{Rule: "F401", Severity: "hint", Message: "hidden hint"},
			{Rule: "other", Severity: "error", Message: "not selected"},
		},
		Coverage: []sdk.Coverage{{Status: "unresolved", Message: "missing files"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	in := sdk.Input{Facts: facts, Options: map[string]any{"minimumSeverity": "warning", "server": "ruff", "checks": []any{"F401"}}}
	out := check(in)
	if len(out.Findings) != 1 || out.Findings[0].Message != "[ruff/F401] unused import" || len(out.Coverage) != 1 || out.Coverage[0].Status != "unresolved" {
		t.Fatal(out)
	}
	in.Options["checks"] = []any{}
	in.Options["minimumSeverity"] = "hint"
	if out = check(in); len(out.Findings) != 3 {
		t.Fatal(out)
	}
}
