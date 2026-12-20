package main

import (
	"encoding/json"
	"fmt"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func main() { sdk.Run(check) }

func matches(patterns any, name string) bool {
	values, _ := patterns.([]any)
	for _, pattern := range values {
		if sdk.Match(pattern.(string), name) {
			return true
		}
	}
	return false
}

func check(in sdk.Input) (out sdk.Output) {
	var data struct {
		Coverage   []sdk.Coverage
		Parameters []struct {
			Path, Function, Parameter, Concrete, Issue string
			Range                                      sdk.Range
		}
	}
	if err := json.Unmarshal(in.Facts, &data); err != nil {
		out.Coverage = []sdk.Coverage{{Path: ".", Status: "unresolved", Message: "Boundary facts unavailable: " + err.Error()}}
		return
	}
	out.Coverage = data.Coverage
	for _, p := range data.Parameters {
		if !matches(in.Options["functions"], p.Function) || matches(in.Options["exemptFunctions"], p.Function) {
			continue
		}
		where := p.Function + " parameter " + p.Parameter
		if p.Issue != "" {
			out.Coverage = append(out.Coverage, sdk.Coverage{Path: p.Path, Range: p.Range, Status: "unresolved", Message: where + ": " + p.Issue})
		} else if p.Concrete != "" {
			out.Findings = append(out.Findings, sdk.Finding{Path: p.Path, Range: p.Range, Message: fmt.Sprintf("%s depends on concrete type %s. Use an interface or protocol.", where, p.Concrete)})
		}
	}
	return
}
