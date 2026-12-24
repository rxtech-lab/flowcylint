package engine

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"github.com/rxtech-lab/flowcylint/internal/adapters/lsp"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/lspfacts"
)

func collectDeadCode(ctx context.Context, root string, input sdk.Input, p policy.Policy) (json.RawMessage, error) {
	languages := input.Options["languages"].([]any)
	// A slow server must not consume the other languages' deadline. Merge
	// results in catalog order so concurrent responses produce stable output.
	reports := make([]lspfacts.Report, len(p.Catalog))
	var wg sync.WaitGroup
	for i, rule := range p.Catalog {
		spec := rule.Diagnostics
		if spec == nil || !slices.Contains(languages, any(spec.Language)) {
			continue
		}
		// Inherit only the server selection, even for disabled LSP rules.
		// The dead-code rule has its own path filters and needs hints.
		in := input
		in.Options = map[string]any{"server": p.Effective[rule.ID].Options["server"]}
		wg.Go(func() {
			report, err := lsp.CollectReport(ctx, root, in, spec)
			if err != nil {
				report.Coverage = append(report.Coverage, sdk.Coverage{Path: ".", Status: "unresolved", Message: err.Error()})
			}
			reports[i] = report
		})
	}
	wg.Wait()
	var out lspfacts.Report
	for _, report := range reports {
		out.Findings = append(out.Findings, report.Findings...)
		out.Coverage = append(out.Coverage, report.Coverage...)
	}
	return json.Marshal(out)
}
