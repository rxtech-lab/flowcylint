package main

import (
	"encoding/json"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"fmt"
)

func main() { sdk.Run(check) }

// The host already restricted diagnostics to the documents in this scan.
// The guest owns filtering so the same facts can be evaluated independently.
func check(in sdk.Input) sdk.Output {
	var facts sdk.Output
	if err := json.Unmarshal(in.Facts, &facts); err != nil {
		return sdk.Output{Coverage: []sdk.Coverage{{Path: ".", Status: "unresolved", Message: fmt.Sprintf("Invalid LSP diagnostics: %v", err)}}}
	}
	ranks := map[string]int{"error": 1, "warning": 2, "information": 3, "hint": 4}
	level, _ := in.Options["minimumSeverity"].(string)
	checks := map[string]bool{}
	codes, _ := in.Options["checks"].([]any)
	for _, code := range codes {
		checks[code.(string)] = true
	}
	out := sdk.Output{Coverage: facts.Coverage}
	for _, f := range facts.Findings {
		if ranks[f.Severity] > ranks[level] || len(checks) > 0 && !checks[f.Rule] {
			continue
		}
		tag := fmt.Sprint(in.Options["server"])
		if f.Rule != "" {
			tag += "/" + f.Rule
		}
		f.Message = "[" + tag + "] " + f.Message
		out.Findings = append(out.Findings, f)
	}
	return out
}
