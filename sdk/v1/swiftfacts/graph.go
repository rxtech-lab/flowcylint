// Package swiftfacts describes version 1 of flowcylint-swift's graph.
package swiftfacts

import sdk "github.com/rxtech-lab/flowcylint/sdk/v1"

type Site struct {
	Path   string    `json:"path"`
	Module string    `json:"module"`
	Range  sdk.Range `json:"range"`
}

type Reference struct {
	Name string `json:"name"`
	Site Site   `json:"site"`
	// The host attaches one unique declaration, never a guess based on a
	// name in another target. The guest checks its provenance before use.
	Target *Site  `json:"target,omitempty"`
	Source string `json:"source,omitempty"`
}
type Read struct {
	Model       Reference `json:"model"`
	Property    string    `json:"property"`
	Site        Site      `json:"site"`
	Conditional *Site     `json:"conditional,omitempty"`
}
type Scope struct {
	Writes []Reference `json:"writes"`
	Opaque *Site       `json:"opaque,omitempty"`
	// An opaque modifier prevents reasoning about earlier suppliers.
	// Writes inside the modifier still reach its direct content.
	Modifier *Site `json:"modifier,omitempty"`
}
type Edge struct {
	View  Reference `json:"view"`
	Scope Scope     `json:"scope"`
}
type View struct {
	Declaration Reference `json:"declaration"`
	Reads       []Read    `json:"reads"`
	Edges       []Edge    `json:"edges"`
}
type Root struct {
	Name  string `json:"name"`
	Site  Site   `json:"site"`
	Edges []Edge `json:"edges"`
}
type Problem struct {
	Message string `json:"message"`
	Site    Site   `json:"site"`
}
type Graph struct {
	Version int         `json:"version"`
	Models  []Reference `json:"models"`
	Views   []View      `json:"views"`
	Roots   []Root      `json:"roots"`
	Issues  []Problem   `json:"issues"`
}
