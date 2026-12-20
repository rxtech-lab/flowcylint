// Package sdk defines the JSON ABI for version 1 WASI guests.
// Guests receive one request on stdin and write one result on stdout.
package sdk

import (
	"encoding/json"
	"github.com/bmatcuk/doublestar/v4"
	"os"
)

type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}
type File struct {
	Path  string `json:"path"`
	Lines int    `json:"lines"`
	// Content is populated only for plugins requesting the file.content fact.
	Content string `json:"content,omitempty"`
}
type Root struct {
	Path     string         `json:"path"`
	Language string         `json:"language"`
	Targets  []string       `json:"targets,omitempty"`
	Preset   map[string]any `json:"preset,omitempty"`
}
type Input struct {
	Version int             `json:"version"`
	Files   []File          `json:"files,omitempty"`
	Dirs    []string        `json:"dirs,omitempty"`
	Roots   []Root          `json:"roots,omitempty"`
	Facts   json.RawMessage `json:"facts,omitempty"`
	Options map[string]any  `json:"options"`
}
type Finding struct {
	CanReviewSplit *bool    `json:"canReviewSplit,omitempty"`
	Rule           string   `json:"rule"`
	Path           string   `json:"path"`
	Message        string   `json:"message"`
	Severity       string   `json:"severity"`
	Range          Range    `json:"range"`
	Route          []string `json:"route,omitempty"`
}
type Coverage struct {
	Rule    string   `json:"rule"`
	Path    string   `json:"path"`
	Status  string   `json:"status"`
	Message string   `json:"message"`
	Range   Range    `json:"range"`
	Route   []string `json:"route,omitempty"`
}
type Output struct {
	Findings []Finding  `json:"findings"`
	Coverage []Coverage `json:"coverage"`
}

func Match(pattern, path string) bool {
	matched, err := doublestar.Match(pattern, path)
	return matched && err == nil
}
func Run(check func(Input) Output) {
	var in Input
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		panic(err)
	}
	if in.Version != 1 {
		panic("unsupported fact format")
	}
	if err := json.NewEncoder(os.Stdout).Encode(check(in)); err != nil {
		panic(err)
	}
}
