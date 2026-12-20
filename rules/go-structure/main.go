package main

import (
	"encoding/json"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/gofacts"
	"fmt"
	"path"
	"strings"
)

func main() { sdk.Run(check) }
func check(in sdk.Input) (out sdk.Output) {
	var facts gofacts.Facts
	if err := json.Unmarshal(in.Facts, &facts); err != nil {
		out.Coverage = []sdk.Coverage{{Path: ".", Status: "unresolved", Message: err.Error()}}
		return
	}
	out.Coverage = facts.Issues
	first := map[string]string{}
	primary := map[string]bool{}
	for _, v := range facts.Items {
		option := in.Options[v.Kind]
		if strings.HasSuffix(v.Path, "_test.go") && (v.Kind == "publicComments" || v.Kind == "magicNumbers") {
			continue
		}
		msg := v.Name
		switch value := option.(type) {
		case float64:
			if value <= 0 {
				continue
			}
			if v.Kind == "duplicateLines" {
				if v.Count < int(value) {
					continue
				}
				loc := first[v.Name]
				if loc == "" {
					first[v.Name] = fmt.Sprintf("%s:%d", v.Path, v.Range.Start.Line+1)
					continue
				}
				msg = "Repeated function body, also in " + loc
			} else {
				if v.Count <= int(value) {
					continue
				}
				msg = fmt.Sprintf("%s: %d exceeds %d", v.Name, v.Count, int(value))
			}
		case bool:
			if !value {
				continue
			}
			if v.Kind == "primaryType" {
				if primary[v.Path] {
					continue
				}
				primary[v.Path] = true
				base := strings.ReplaceAll(strings.TrimSuffix(path.Base(v.Path), ".go"), "_", "")
				if strings.EqualFold(base, v.Name) {
					continue
				}
				msg = "Filename should match primary type " + v.Name
			}
		case []any:
			if len(value) == 0 {
				continue
			}
			matched := false
			for _, pat := range value {
				target := v.Name
				if v.Kind == "settingsLoaders" {
					target = v.Path
				}
				matched = matched || sdk.Match(pat.(string), target)
			}
			if v.Kind == "settingsLoaders" {
				if matched {
					continue
				}
			} else if !matched {
				continue
			} else if v.Kind == "interfacePackages" {
				if v.Count == 0 {
					out.Coverage = append(out.Coverage, sdk.Coverage{Path: v.Path, Range: v.Range, Status: "unresolved", Message: "Cross-package parameter requires type evidence for " + v.Name})
					continue
				}
				msg = "Use an interface for this concrete dependency from " + v.Name
			} else {
				msg = "Forbidden dependency " + v.Name
			}
		default:
			continue
		}
		out.Findings = append(out.Findings, sdk.Finding{Message: msg, Path: v.Path, Range: v.Range})
	}
	return
}
