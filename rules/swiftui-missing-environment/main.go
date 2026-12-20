package main

import (
	"encoding/json"
	"fmt"
	"slices"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/swiftfacts"
)

func main() { sdk.Run(check) }

type analysis struct {
	out       sdk.Output
	useLSP    bool
	views     map[swiftfacts.Site]swiftfacts.View
	visiting  map[swiftfacts.Site]bool
	remaining int
}

func check(input sdk.Input) sdk.Output {
	var graph swiftfacts.Graph
	if err := json.Unmarshal(input.Facts, &graph); err != nil || graph.Version != 1 {
		return sdk.Output{Coverage: []sdk.Coverage{{Status: "unresolved", Message: "Invalid flowcylint-swift fact format"}}}
	}
	a := analysis{useLSP: input.Options["useLsp"] == true, views: make(map[swiftfacts.Site]swiftfacts.View), visiting: make(map[swiftfacts.Site]bool), remaining: 100000}
	for _, issue := range graph.Issues {
		a.unresolved(issue.Site, nil, issue.Message)
	}
	for _, v := range graph.Views {
		a.views[v.Declaration.Site] = v
	}
	for _, root := range graph.Roots {
		a.walk(root.Edges, []string{root.Name}, nil, nil, nil, false)
	}
	return a.out
}

func (a *analysis) resolved(ref swiftfacts.Reference) bool {
	return ref.Target != nil && (ref.Source == "helper" || a.useLSP && ref.Source == "sourcekit-lsp")
}

func (a *analysis) unresolved(s swiftfacts.Site, route []string, msg string) {
	a.out.Coverage = append(a.out.Coverage, sdk.Coverage{Path: s.Path, Range: s.Range, Route: route, Status: "unresolved", Message: msg})
}

// A write lives on the edge into the constructed view, never on its
// parent. Keep the stack path-specific, including when a view has two roots.
func (a *analysis) walk(edges []swiftfacts.Edge, route []string, writes []swiftfacts.Site, unknown, modifier *swiftfacts.Site, lsp bool) {
	for _, edge := range edges {
		a.remaining--
		if a.remaining < 0 || len(route) > 256 {
			if a.remaining == -1 || len(route) > 256 {
				a.unresolved(edge.View.Site, route, "Route traversal limit reached")
			}
			return
		}
		ref := edge.View
		path := append(slices.Clone(route), ref.Name)
		if !a.resolved(ref) {
			a.unresolved(ref.Site, path, "Unknown view identity: "+ref.Name)
			continue
		}
		view, ok := a.views[*ref.Target]
		if !ok || a.visiting[*ref.Target] {
			a.unresolved(ref.Site, path, "Incomplete or recursive view: "+ref.Name)
			continue
		}
		supplied := writes
		opaque := unknown
		intervening := modifier
		viaLSP := lsp || ref.Source == "sourcekit-lsp"
		if edge.Scope.Opaque != nil {
			opaque = edge.Scope.Opaque
		}
		if edge.Scope.Modifier != nil {
			intervening = edge.Scope.Modifier
			supplied = nil
		}
		for _, write := range edge.Scope.Writes {
			if !a.resolved(write) {
				// A nonoptional object with unknown identity could satisfy a
				// missing read, but cannot invalidate an independent supplier.
				intervening = &write.Site
				continue
			}
			supplied = append(supplied, *write.Target)
			viaLSP = viaLSP || write.Source == "sourcekit-lsp"
		}
		seen := map[string]bool{}
		for _, read := range view.Reads {
			if seen[read.Property] {
				continue
			}
			seen[read.Property] = true
			if !a.resolved(read.Model) {
				a.unresolved(read.Model.Site, path, "Unknown observable identity: "+read.Model.Name)
				continue
			}
			if opaque != nil {
				a.unresolved(*opaque, path, "Uncertain environment supplier or branch for "+read.Property)
				continue
			}
			present := slices.Contains(supplied, *read.Model.Target)
			if !present && read.Conditional != nil {
				a.unresolved(*read.Conditional, path, "Conditional environment read: "+read.Property)
				continue
			}
			if !present && intervening != nil {
				a.unresolved(*intervening, path, "Unknown environment supplier for "+read.Property)
				continue
			}
			source := "helper"
			if viaLSP || read.Model.Source == "sourcekit-lsp" {
				source = "helper and sourcekit-lsp"
			}
			msg := fmt.Sprintf("%s for %s (%s)", read.Model.Name, read.Property, source)
			if !present {
				msg = "Missing " + msg
				a.out.Findings = append(a.out.Findings, sdk.Finding{Message: msg, Path: read.Site.Path, Range: read.Site.Range, Route: path})
			} else {
				msg = "Supplied " + msg
			}
			a.out.Coverage = append(a.out.Coverage, sdk.Coverage{Path: read.Site.Path, Range: read.Site.Range, Route: path, Status: "verified", Message: msg})
		}
		a.visiting[*ref.Target] = true
		a.walk(view.Edges, path, supplied, opaque, intervening, viaLSP)
		delete(a.visiting, *ref.Target)
	}
}
