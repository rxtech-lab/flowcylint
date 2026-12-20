package main

import (
	"encoding/json"
	"slices"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	f "github.com/rxtech-lab/flowcylint/sdk/v1/swiftfacts"
)

func graph() f.Graph {
	link := func(name string) f.Reference {
		site := f.Site{Path: name + ".swift", Module: "App"}
		return f.Reference{Name: name, Site: site, Source: "helper", Target: &site}
	}
	model, view, parent := link("SettingsNavigation"), link("SettingsView"), link("SettingsRoot")
	read := f.Read{Model: model, Property: "navigation", Site: f.Site{Path: "SettingsView.swift"}}
	supply := f.Scope{Writes: []f.Reference{model}}
	return f.Graph{Version: 1, Models: []f.Reference{model}, Views: []f.View{
		{Declaration: view, Reads: []f.Read{read, read}},
		{Declaration: parent, Edges: []f.Edge{{View: view}}},
	}, Roots: []f.Root{
		{Name: "Settings", Edges: []f.Edge{{View: parent}}},
		{Name: "#Preview", Edges: []f.Edge{{View: view, Scope: supply}}},
	}}
}

func run(t *testing.T, g f.Graph, lsp bool) sdk.Output {
	t.Helper()
	b, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	return check(sdk.Input{Facts: b, Options: map[string]any{"useLsp": lsp}})
}

func TestScopesAndUncertainty(t *testing.T) {
	g := graph()
	out := run(t, g, false)
	if len(out.Findings) != 1 || !slices.Equal(out.Findings[0].Route, []string{"Settings", "SettingsRoot", "SettingsView"}) || len(out.Coverage) != 2 {
		t.Fatalf("routes: %+v", out)
	}
	g.Roots[0].Edges[0].Scope = g.Roots[1].Edges[0].Scope
	if out = run(t, g, false); len(out.Findings) > 0 {
		t.Fatalf("ancestor: %+v", out)
	}
	g.Roots[0].Edges[0].Scope = f.Scope{}
	g.Views[1].Edges[0].Scope = g.Roots[1].Edges[0].Scope
	if out = run(t, g, false); len(out.Findings) > 0 {
		t.Fatalf("on view: %+v", out)
	}
	g.Views[1].Edges[0].Scope = f.Scope{}
	g.Roots[1].Edges[0].Scope = f.Scope{Opaque: &f.Site{Path: "Wrapper.swift"}}
	if out = run(t, g, false); len(out.Findings) != 1 || out.Coverage[1].Status != "unresolved" || out.Coverage[1].Path != "Wrapper.swift" {
		t.Fatalf("opaque: %+v", out)
	}
}

func TestGuestRejectsIndirectLSPFacts(t *testing.T) {
	g := graph()
	g.Roots[0].Edges[0].View.Source = "sourcekit-lsp"
	if out := run(t, g, true); len(out.Findings) != 1 {
		t.Fatalf("enabled: %+v", out)
	}
	if out := run(t, g, false); len(out.Findings) > 0 || out.Coverage[0].Status != "unresolved" {
		t.Fatalf("disabled: %+v", out)
	}
}

func TestUnresolvedWriteKeepsIndependentEvidence(t *testing.T) {
	g := graph()
	foreign := f.Reference{Name: "OtherModel", Site: f.Site{Path: "Other.swift"}}
	g.Roots[0].Edges[0].Scope.Writes = []f.Reference{foreign}
	g.Roots[1].Edges[0].Scope.Writes = append(g.Roots[1].Edges[0].Scope.Writes, foreign)
	out := run(t, g, false)
	if len(out.Findings) != 0 || out.Coverage[0].Status != "unresolved" ||
		out.Coverage[0].Path != foreign.Site.Path || out.Coverage[1].Status != "verified" {
		t.Fatalf("unknown alongside direct supply: %+v", out)
	}
}

func TestConditionalReadsAndOpaqueModifier(t *testing.T) {
	g := graph()
	marker := &f.Site{Path: "Conditional.swift"}
	g.Views[0].Reads[0].Conditional = marker
	if out := run(t, g, false); len(out.Findings) != 0 || out.Coverage[0].Status != "unresolved" ||
		out.Coverage[0].Path != marker.Path || out.Coverage[1].Status != "verified" {
		t.Fatalf("conditional read: %+v", out)
	}
	g.Views[0].Reads[0].Conditional = nil
	g.Roots[0].Edges[0].Scope = g.Roots[1].Edges[0].Scope
	g.Views[1].Edges[0].Scope.Modifier = marker
	if out := run(t, g, false); len(out.Findings) != 0 || out.Coverage[0].Status != "unresolved" {
		t.Fatalf("opaque modifier: %+v", out)
	}
	g.Views[1].Edges[0].Scope.Writes = g.Roots[1].Edges[0].Scope.Writes
	if out := run(t, g, false); len(out.Findings) != 0 || out.Coverage[0].Status != "verified" {
		t.Fatalf("inner injection: %+v", out)
	}
}
