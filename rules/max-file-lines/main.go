package main

import (
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"fmt"
)

func main() { sdk.Run(check) }
func check(in sdk.Input) (out sdk.Output) {
	max := int(in.Options["maxLines"].(float64))
	for _, f := range in.Files {
		if f.Lines > max {
			out.Findings = append(out.Findings, sdk.Finding{Path: f.Path, Message: fmt.Sprintf("%d lines exceeds the limit of %d", f.Lines, max), Range: sdk.Range{Start: sdk.Position{Line: max}, End: sdk.Position{Line: max}}})
		}
	}
	return
}
