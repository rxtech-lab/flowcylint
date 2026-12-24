package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/lspfacts"
)

func TestDeclarationDiagnostics(t *testing.T) {
	// These servers can report codes without the Unnecessary tag.
	for _, tc := range []struct {
		server, path, code, message string
		want                        bool
	}{
		{"typescript-language-server", "app.ts", "6133", "'unusedVariable' is declared but its value is never read.", true},
		{"typescript-language-server", "app.ts", "6133", "'unusedFunction' is declared but its value is never read.", true},
		{"typescript-language-server", "app.ts", "6196", "'UnusedClass' is declared but never used.", true},
		{"typescript-language-server", "app.js", "6133", "'unusedVariable' is declared but its value is never read.", true},
		{"typescript-language-server", "app.js", "6133", "'unusedFunction' is declared but its value is never read.", true},
		{"typescript-language-server", "app.js", "6196", "'UnusedClass' is declared but never used.", true},
		{"vtsls", "app.js", "7027", "Unreachable code detected.", true},
		{"typescript-language-server", "app.ts", "2322", "Type 'string' is not assignable to type 'number'.", false},
		{"pyright-langserver", "app.py", "reportUnusedVariable", "Variable is not accessed", true},
		{"pyright-langserver", "app.py", "reportUnusedFunction", "Function is not accessed", true},
		{"pyright-langserver", "app.py", "reportUnusedClass", "Class is not accessed", true},
		{"pyright-langserver", "app.py", "reportUndefinedVariable", "Name is not defined", false},
		{"basedpyright-langserver", "app.py", "reportUnreachable", "Code is unreachable", true},
		{"ruff", "app.py", "F841", "Local variable is assigned to but never used", true},
		{"ruff", "app.py", "F821", "Undefined name", false},
	} {
		d := lspfacts.Diagnostic{Server: tc.server, Finding: sdk.Finding{Path: tc.path, Rule: tc.code, Message: tc.message}}
		if got := deadCode(d); got != tc.want {
			t.Errorf("%s %s %s: %q, got %t, want %t", tc.server, tc.path, tc.code, tc.message, got, tc.want)
		}
	}
}

func TestPyrightPrefersCodedUnusedSymbols(t *testing.T) {
	hint := lspfacts.Diagnostic{
		Server: "pyright-langserver", Source: "Pyright", Tags: []int{1},
		Finding: sdk.Finding{Path: "app.py", Severity: "hint", Message: `"_value" is not accessed`},
	}
	coded := hint
	coded.Tags = nil
	coded.Rule, coded.Severity, coded.Message = "reportUnusedVariable", "warning", "Variable "+hint.Message
	otherFile, otherRange, otherServer, otherHint := hint, hint, hint, hint
	otherFile.Path = "lib.py"
	otherRange.Range.Start.Line = 2
	otherServer.Server = "basedpyright-langserver"
	otherHint.Message = "Code is unreachable"
	for _, pair := range [][]lspfacts.Diagnostic{{coded, hint}, {hint, coded}} {
		report := lspfacts.Report{Findings: append(pair, otherFile, otherRange, otherServer, otherHint)}
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		got := check(sdk.Input{Facts: data})
		want := []lspfacts.Diagnostic{coded, otherFile, otherRange, otherServer, otherHint}
		if len(got.Findings) != len(want) {
			t.Fatalf("unexpected findings: %+v", got.Findings)
		}
		for i, d := range want {
			f := got.Findings[i]
			if f.Rule != d.Rule || f.Severity != d.Severity || f.Path != d.Path || f.Range != d.Range || !strings.HasSuffix(f.Message, "] "+d.Message) {
				t.Errorf("finding %d: got %+v, want %+v", i, f, d)
			}
		}
	}
}

func TestGoAnalyzerSource(t *testing.T) {
	for _, tc := range []struct {
		source, code string
		tags         []int
		want         bool
	}{
		{"compiler", "UnusedVar", nil, true},
		{"compiler", "UnusedImport", nil, true},
		{"unusedfunc", "default", nil, true},
		{"unusedparams", "default", nil, true},
		{"unreachable", "default", nil, true},
		{"", "unusedfunc", nil, true},
		{"compiler", "UndeclaredName", nil, false},
		// Modernization suggestions can mark text for removal without identifying dead code.
		{"simplifyrange", "default", []int{1}, false},
	} {
		d := lspfacts.Diagnostic{Server: "gopls", Source: tc.source, Tags: tc.tags, Finding: sdk.Finding{Rule: tc.code}}
		if got := deadCode(d); got != tc.want {
			t.Errorf("gopls %s/%s: got %t, want %t", tc.source, tc.code, got, tc.want)
		}
	}
}

func TestSwiftCompilerMessages(t *testing.T) {
	// SourceKit omits codes on some diagnostics and shares no-usage with
	// expressions whose result is discarded but which can have side effects.
	for _, tc := range []struct {
		code, message string
		want          bool
	}{
		{"no-usage", "Initialization of immutable value 'unusedLocal' was never used; consider replacing with assignment to '_' or removing it", true},
		{"", "Initialization of variable 'unusedVar' was never used", true},
		{"no-usage", "Value 'x' was defined but never used; consider replacing with boolean test", true},
		{"no-usage", "Integer literal is unused", true},
		{"", "Variable 'writtenOnly' was written to, but never read", true},
		{"", "Code after 'return' will never be executed", true},
		{"", "Will never be executed", true},
		{"no-usage", "Result of call to 'afterReturn()' is unused", false},
		{"no-usage", "Result of operator '+' is unused", false},
		{"variable-never-mutated", "Variable 'unchanged' was never mutated; consider changing to 'let' constant", false},
	} {
		d := lspfacts.Diagnostic{Server: "sourcekit-lsp", Finding: sdk.Finding{Rule: tc.code, Message: tc.message}}
		if got := deadCode(d); got != tc.want {
			t.Errorf("sourcekit-lsp %q: got %t, want %t", tc.message, got, tc.want)
		}
	}
}

func TestUncodedHintAndPartialCoverage(t *testing.T) {
	hint := sdk.Finding{Path: "app.py", Severity: "hint", Message: "Symbol is not accessed", Range: sdk.Range{End: sdk.Position{Character: 6}}}
	report := lspfacts.Report{
		Findings: []lspfacts.Diagnostic{
			{Server: "pyright-langserver", Tags: []int{1}, Finding: hint},
			{Server: "pyright-langserver", Tags: []int{2}, Finding: sdk.Finding{Path: "app.py", Message: "Deprecated API"}},
		},
		Coverage: []sdk.Coverage{{Path: "src", Status: "unresolved", Message: "gopls missing"}},
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	got := check(sdk.Input{Facts: data})
	hint.Message = "[pyright-langserver] " + hint.Message
	want := sdk.Output{Findings: []sdk.Finding{hint}, Coverage: report.Coverage}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
