// A portable third-party plugin. Build this directory for GOOS=wasip1 GOARCH=wasm.
package main

import (
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func main() { sdk.Run(check) }

func check(in sdk.Input) (out sdk.Output) {
	marker := in.Options["marker"].(string)
	for _, file := range in.Files {
		for line, text := range strings.Split(file.Content, "\n") {
			if strings.Contains(text, marker) {
				start := sdk.Position{Line: line}
				out.Findings = append(out.Findings, sdk.Finding{
					Path: file.Path, Message: "Resolve " + marker + " before shipping.",
					Range: sdk.Range{Start: start, End: start},
				})
			}
		}
	}
	return out
}
