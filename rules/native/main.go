package main

import (
	"encoding/json"
	"fmt"
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func main() { sdk.Run(check) }

// The host normalizes provider output. Evaluate the team's selection in
// the guest, retaining coverage even when a provider reports no findings.
func check(in sdk.Input) sdk.Output {
	var facts sdk.Output
	if err := json.Unmarshal(in.Facts, &facts); err != nil {
		return sdk.Output{Coverage: []sdk.Coverage{{Path: ".", Status: "unresolved", Message: fmt.Sprintf("Invalid native diagnostics: %v", err)}}}
	}
	selected, _ := in.Options["checks"].([]any)
	out := sdk.Output{Coverage: facts.Coverage}
	for _, f := range facts.Findings {
		if len(selected) > 0 && !matches(selected, f.Rule) {
			continue
		}
		f.Message = "[" + f.Rule + "] " + f.Message
		out.Findings = append(out.Findings, f)
	}
	return out
}

func matches(patterns []any, key string) bool {
	for _, p := range patterns {
		if pattern := p.(string); pattern == key || strings.HasSuffix(pattern, "/*") && strings.HasPrefix(key, strings.TrimSuffix(pattern, "*")) {
			return true
		}
	}
	return false
}
