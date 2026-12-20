package native

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"unicode/utf16"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

type location struct{ Row, Column int }
type diagnostic struct {
	file, code, message string
	start, end          location
}

// Providers use one-based coordinates. Go counts UTF-8 bytes, Ruff counts
// Unicode scalars, and ESLint and SwiftLint already supply UTF-16 columns.
func (d diagnostic) span(tool, name string) (sdk.Range, error) {
	convert := func(loc location) sdk.Position {
		return sdk.Position{Line: max(0, loc.Row-1), Character: max(0, loc.Column-1)}
	}
	a, b := convert(d.start), convert(d.end)
	if d.end.Row == 0 {
		b = a
	}
	if tool == "ruff" || tool == "golangci-lint" {
		f, err := os.Open(name)
		if err != nil {
			return sdk.Range{}, err
		}
		defer f.Close()
		reader := bufio.NewReader(f)
		for i := 0; i <= b.Line; i++ {
			line, err := reader.ReadString('\n')
			if err != nil && len(line) == 0 {
				return sdk.Range{}, err
			}
			for _, pos := range []*sdk.Position{&a, &b} {
				if pos.Line != i {
					continue
				}
				if tool == "golangci-lint" {
					pos.Character = len(utf16.Encode([]rune(line[:min(pos.Character, len(line))])))
				} else {
					runes := []rune(line)
					pos.Character = len(utf16.Encode(runes[:min(pos.Character, len(runes))]))
				}
			}
		}
	}
	return sdk.Range{Start: a, End: b}, nil
}

func decode(tool string, raw []byte) ([]diagnostic, error) {
	var result []diagnostic
	switch tool {
	case "golangci-lint":
		var doc struct {
			Issues []struct {
				FromLinter, Text string
				Pos              struct {
					Filename     string
					Line, Column int
				}
			}
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, i := range doc.Issues {
			result = append(result, diagnostic{i.Pos.Filename, i.FromLinter, i.Text, location{i.Pos.Line, i.Pos.Column}, location{}})
		}
	case "swiftlint":
		var doc []struct {
			File, Reason    string
			Line, Character int
			RuleID          string `json:"rule_id"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, i := range doc {
			result = append(result, diagnostic{i.File, i.RuleID, i.Reason, location{i.Line, i.Character}, location{}})
		}
	case "eslint":
		var doc []struct {
			FilePath string
			Messages []struct {
				RuleID, Message                  string
				Line, Column, EndLine, EndColumn int
			}
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, f := range doc {
			for _, i := range f.Messages {
				result = append(result, diagnostic{f.FilePath, i.RuleID, i.Message, location{i.Line, i.Column}, location{i.EndLine, i.EndColumn}})
			}
		}
	case "ruff":
		var doc []struct {
			Filename, Code, Message string
			Location                location
			End                     location `json:"end_location"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		for _, i := range doc {
			result = append(result, diagnostic{i.Filename, i.Code, i.Message, i.Location, i.End})
		}
	default:
		return nil, errors.New("unknown provider")
	}
	return result, nil
}
