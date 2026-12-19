package gofacts

import "flowcylint/sdk/v1"

type Fact struct {
	Path, Kind, Name string
	Range            sdk.Range
	Count            int
}
type Facts struct {
	Items  []Fact
	Issues []sdk.Coverage
}
