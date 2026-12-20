package main

import (
	"encoding/json"
	"github.com/rxtech-lab/flowcylint/sdk/v1/gofacts"
	"fmt"
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func main() { sdk.Run(check) }

func check(in sdk.Input) sdk.Output {
	var out sdk.Output
	report := func(name, reason string) {
		out.Findings = append(out.Findings, sdk.Finding{Path: name, Message: reason})
	}
	required, _ := in.Options["requiredFiles"].([]any)
	allowed, _ := in.Options["allowedTrees"].([]any)
	matched := make([]bool, len(required))
	for _, f := range in.Files {
		for i, v := range required {
			if sdk.Match(v.(string), f.Path) {
				matched[i] = true
			}
		}
		if len(allowed) > 0 && !permits(allowed, f.Path, false) {
			report(f.Path, "File is outside the allowed trees")
		}
	}
	if len(allowed) > 0 {
		for _, dir := range in.Dirs {
			if dir != "." && !permits(allowed, dir, true) {
				report(dir, "Folder is outside the allowed trees")
			}
		}
	}
	for i, v := range required {
		if !matched[i] {
			report(v.(string), fmt.Sprintf("No file matches required path %q", v))
		}
	}
	if len(in.Facts) > 0 {
		var facts gofacts.Facts
		if err := json.Unmarshal(in.Facts, &facts); err != nil {
			out.Coverage = append(out.Coverage, sdk.Coverage{Path: ".", Status: "unresolved", Message: err.Error()})
		} else {
			out.Coverage = append(out.Coverage, facts.Issues...)
			for _, fact := range facts.Items {
				switch fact.Kind {
				case "missingFile":
					report(fact.Path, "Missing required JSON configuration")
				case "missingKey":
					report(fact.Path, "Missing required key "+fact.Name)
				}
			}
		}
	}
	return out
}

// A bare folder path includes its descendants. Allow ancestors when an
// explicit subtree is listed, without permitting sibling files.
func permits(patterns []any, name string, directory bool) bool {
	for _, v := range patterns {
		pattern := strings.TrimSuffix(v.(string), "/")
		if sdk.Match(pattern, name) || strings.HasPrefix(name, pattern+"/") {
			return true
		}
		if directory {
			parts := strings.Split(pattern, "/")
			for i := range parts {
				if sdk.Match(strings.Join(parts[:i+1], "/"), name) {
					return true
				}
			}
		}
	}
	return false
}
