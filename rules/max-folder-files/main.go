package main

import (
	"fmt"
	"path"
	"sort"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func main() { sdk.Run(check) }

func check(in sdk.Input) sdk.Output {
	limit := int(in.Options["maxFiles"].(float64))
	counts := map[string]int{}
	for _, f := range in.Files {
		counts[path.Dir(f.Path)]++
	}
	var over []string
	for dir, n := range counts {
		if n > limit {
			over = append(over, dir)
		}
	}
	sort.Strings(over)
	var out sdk.Output
	for _, dir := range over {
		out.Findings = append(out.Findings, sdk.Finding{
			Path: dir, Message: fmt.Sprintf("%s contains %d immediate files (limit %d)", dir, counts[dir], limit),
		})
	}
	return out
}
