package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/lspfacts"
)

func main() { sdk.Run(check) }

func check(in sdk.Input) sdk.Output {
	var facts lspfacts.Report
	if err := json.Unmarshal(in.Facts, &facts); err != nil {
		return sdk.Output{Coverage: []sdk.Coverage{{
			Path: ".", Status: "unresolved", Message: fmt.Sprintf("Invalid LSP diagnostics: %v", err),
		}}}
	}
	// Pyright may send both a tagged hint and a configured diagnostic for
	// the same symbol, in either order. Only the latter names the symbol kind.
	type hintKey struct {
		server, source, path, message string
		span                          sdk.Range
	}
	coded := make(map[hintKey]bool)
	for _, d := range facts.Findings {
		if (d.Server == "pyright-langserver" || d.Server == "basedpyright-langserver") && pyrightUnusedSymbol(d.Rule) {
			kind := strings.TrimPrefix(d.Rule, "reportUnused")
			message := strings.TrimPrefix(d.Message, kind+" ")
			coded[hintKey{d.Server, d.Source, d.Path, message, d.Range}] = true
		}
	}
	out := sdk.Output{Coverage: facts.Coverage}
	for _, d := range facts.Findings {
		if !deadCode(d) {
			continue
		}
		if d.Rule == "" && d.Severity == "hint" && coded[hintKey{d.Server, d.Source, d.Path, d.Message, d.Range}] {
			continue
		}
		tag := d.Server
		if d.Rule != "" {
			tag += "/" + d.Rule
		}
		d.Message = "[" + tag + "] " + d.Message
		out.Findings = append(out.Findings, d.Finding)
	}
	return out
}

// Include hints regardless of severity. Servers may omit DiagnosticTag.Unnecessary
// or only supply a provider-specific code for some kinds of dead code.
func deadCode(d lspfacts.Diagnostic) bool {
	const unnecessary = 1
	tagged := slices.Contains(d.Tags, unnecessary)
	switch d.Server {
	case "gopls":
		// Analyzer diagnostics often share the code "default". The source
		// distinguishes dead code from style fixes that also delete text.
		if d.Source != "" && d.Source != "compiler" {
			return goAnalyzer(d.Source)
		}
		return tagged || goAnalyzer(d.Rule) || slices.Contains([]string{"UnusedImport", "UnusedVar", "UnusedLabel", "UnusedExpr"}, d.Rule)
	case "typescript-language-server", "vtsls":
		return tagged || slices.Contains([]string{
			"2695", "2869", "6133", "6138", "6192", "6196", "6198", "6199", "6205", "7027", "7028",
		}, d.Rule)
	case "pyright-langserver", "basedpyright-langserver":
		return tagged || pyrightUnusedSymbol(d.Rule) || slices.Contains([]string{
			"reportUnusedExpression", "reportUnusedExcept", "reportUnreachable",
		}, d.Rule)
	case "ruff":
		return tagged || slices.Contains([]string{
			"F401", "F811", "F841", "F842", "ARG001", "ARG002", "ARG003", "ARG004", "ARG005", "B007",
		}, d.Rule)
	case "sourcekit-lsp":
		return tagged || swiftDeadCode(d.Message)
	}
	return tagged
}

func pyrightUnusedSymbol(code string) bool {
	return slices.Contains([]string{"reportUnusedImport", "reportUnusedVariable", "reportUnusedClass", "reportUnusedFunction"}, code)
}

func goAnalyzer(name string) bool {
	return slices.Contains([]string{"unusedfunc", "unusedparams", "unusedvariable", "unusedwrite", "unreachable"}, name)
}

// SourceKit can omit both the code and tags. Match specific compiler messages
// without treating unused call results or never-mutated variables as dead code.
func swiftDeadCode(message string) bool {
	message = strings.ToLower(message)
	return strings.Contains(message, " was never used") ||
		strings.Contains(message, " was defined but never used") ||
		strings.Contains(message, " was written to, but never read") ||
		strings.HasSuffix(message, " literal is unused") ||
		strings.HasSuffix(message, "will never be executed") ||
		message == "unreachable code"
}
