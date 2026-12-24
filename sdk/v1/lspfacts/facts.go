// Package lspfacts describes document diagnostics before rule-specific filtering.
package lspfacts

import sdk "github.com/rxtech-lab/flowcylint/sdk/v1"

// Diagnostic extends the original LSP finding with its provider and LSP metadata.
// Finding.Rule holds the server's diagnostic code, including numeric codes as text.
type Diagnostic struct {
	sdk.Finding
	Server string `json:"server"`
	Source string `json:"source,omitempty"`
	Tags   []int  `json:"tags,omitempty"`
}

type Report struct {
	Findings []Diagnostic   `json:"findings"`
	Coverage []sdk.Coverage `json:"coverage"`
}
