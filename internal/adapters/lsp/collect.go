// Package lsp collects diagnostics from the language servers in the catalog.
package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"time"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/adapters/roots"
	wire "github.com/rxtech-lab/flowcylint/internal/lsp"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/lspfacts"
)

type document struct {
	path, uri, language string
}

func Collect(ctx context.Context, root string, in sdk.Input, spec *catalog.Diagnostics) (json.RawMessage, error) {
	out, err := CollectReport(ctx, root, in, spec)
	if err != nil {
		return nil, err
	}
	return json.Marshal(out)
}

// CollectReport returns one language's diagnostics for rules that combine servers.
func CollectReport(ctx context.Context, root string, in sdk.Input, spec *catalog.Diagnostics) (lspfacts.Report, error) {
	var out lspfacts.Report
	index := slices.IndexFunc(spec.Servers, func(server catalog.Server) bool {
		return server.Name == in.Options["server"]
	})
	if index < 0 {
		return out, fmt.Errorf("unsupported %s server %v", spec.Language, in.Options["server"])
	}
	server := spec.Servers[index]
	byRoot := map[string][]document{}
	for _, f := range in.Files {
		if lang := spec.Documents[path.Ext(f.Path)]; lang != "" {
			owner := roots.Owner(in.Roots, f.Path, spec.Language)
			byRoot[owner] = append(byRoot[owner], document{f.Path, wire.FileURI(root, f.Path), lang})
		}
	}
	// Reserve time for the guest to filter any completed diagnostics even
	// when one server does not finish before the rule deadline.
	if end, ok := ctx.Deadline(); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, end.Add(-min(time.Second, time.Until(end)/5)))
		defer cancel()
	}
	for _, owner := range slices.Sorted(maps.Keys(byRoot)) {
		docs := byRoot[owner]
		results := map[string][]diagnostic{}
		err := run(ctx, server, root, filepath.Join(root, owner), docs, results)
		for _, doc := range docs {
			for _, d := range results[doc.uri] {
				out.Findings = append(out.Findings, lspfacts.Diagnostic{
					Finding: d.finding(doc.path), Server: server.Name, Source: d.Source, Tags: d.Tags,
				})
			}
		}
		noun := "files"
		if len(docs) == 1 {
			noun = "file"
		}
		c := sdk.Coverage{Path: owner, Status: "verified", Message: fmt.Sprintf("%s reported diagnostics for %d %s", server.Name, len(docs), noun)}
		if err != nil {
			c.Status = "unresolved"
			c.Message = fmt.Sprintf("%s (%d/%d files reported): %v", server.Name, len(results), len(docs), err)
		}
		out.Coverage = append(out.Coverage, c)
	}
	return out, nil
}

type diagnostic struct {
	Range    sdk.Range
	Severity int
	Code     any
	Message  string
	Source   string
	Tags     []int
}

func (d diagnostic) finding(name string) sdk.Finding {
	severity := "warning"
	switch d.Severity {
	case 1:
		severity = "error"
	case 3:
		severity = "information"
	case 4:
		severity = "hint"
	}
	code := ""
	if d.Code != nil {
		code = fmt.Sprint(d.Code)
	}
	return sdk.Finding{Rule: code, Severity: severity, Message: d.Message, Path: name, Range: d.Range}
}
