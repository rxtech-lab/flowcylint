package boundaries

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

type swiftDecl struct {
	Kind string `json:"_kind"`
	Name struct {
		Base struct{ Name string } `json:"base_name"`
	}
	Interface string `json:"interface_type"`
	Implicit  bool
	Params    struct {
		Range  struct{ Start, End int }
		Params []swiftDecl
	}
	Members []swiftDecl
}
type swiftFile struct {
	Kind     string `json:"_kind"`
	Filename string
	Items    []swiftDecl
}

// Swift's JSON AST includes compiler-resolved type identities and UTF-8 offsets.
// Compile each set serially to avoid mixing JSON documents from separate jobs.
func swift(ctx context.Context, dir string, names []string) (facts, error) {
	var out facts
	args := []string{"-j1", "-module-name", "FlowcyBoundary", "-suppress-warnings", "-dump-ast", "-Xfrontend", "-dump-ast-format", "-Xfrontend", "json"}
	expected := map[string]bool{}
	for _, name := range names {
		args = append(args, "./"+name)
		expected[name] = true
	}
	cmd := exec.CommandContext(ctx, "swiftc", args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	// The driver emits single-file dumps on stdout and may emit a batch
	// dump on stderr. Keep startup diagnostics out of the JSON stream.
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	raw, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("Swift compiler JSON AST unavailable: %w %.400s", err, diagnostics.Bytes())
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = diagnostics.Bytes()
	}
	var docs []swiftFile
	types := map[string]string{"$sSiD": "", "$sSSD": "", "$sSbD": "", "$sSdD": "", "$sSfD": "", "$sSuD": ""}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	for {
		var doc swiftFile
		err := decoder.Decode(&doc)
		if err == io.EOF {
			break
		}
		if err != nil {
			return out, fmt.Errorf("unsupported Swift compiler JSON: %w", err)
		}
		doc.Filename = filepath.Base(doc.Filename)
		if doc.Kind != "source_file" || !expected[doc.Filename] {
			return out, fmt.Errorf("unexpected source in Swift AST")
		}
		delete(expected, doc.Filename)
		docs = append(docs, doc)
		for _, decl := range doc.Items {
			switch decl.Kind {
			case "protocol", "struct_decl", "class_decl", "enum_decl":
				if !strings.HasSuffix(decl.Interface, "mD") {
					continue
				}
				// The metatype marker is absent from the parameter's value type.
				id := strings.TrimSuffix(decl.Interface, "mD") + "D"
				types[id] = ""
				for _, member := range decl.Members {
					if decl.Kind != "protocol" && member.Kind == "func_decl" && !member.Implicit {
						types[id] = decl.Name.Base.Name
					}
				}
			}
		}
	}
	if len(expected) > 0 {
		return out, fmt.Errorf("incomplete Swift compiler output")
	}
	for _, doc := range docs {
		source, err := os.ReadFile(filepath.Join(dir, doc.Filename))
		if err != nil {
			return out, err
		}
		pos := func(offset int) sdk.Position {
			prefix := source[:offset]
			return sdk.Position{Line: bytes.Count(prefix, []byte{'\n'}), Character: len(utf16.Encode([]rune(string(prefix[bytes.LastIndexByte(prefix, '\n')+1:]))))}
		}
		var inspect func(swiftDecl) error
		inspect = func(fn swiftDecl) error {
			for _, m := range fn.Members {
				if err := inspect(m); err != nil {
					return err
				}
			}
			if fn.Kind != "func_decl" || fn.Implicit || len(fn.Params.Params) == 0 {
				return nil
			}
			r := fn.Params.Range
			if r.Start < 0 || r.End <= r.Start || r.End >= len(source) || source[r.Start] != '(' || source[r.End] != ')' {
				return fmt.Errorf("unsupported parameter range in %s", doc.Filename)
			}
			for _, arg := range fn.Params.Params {
				concrete, known := types[arg.Interface]
				if known && concrete == "" {
					continue
				}
				p := parameter{Path: doc.Filename, Function: fn.Name.Base.Name, Parameter: arg.Name.Base.Name, Concrete: concrete,
					Range: sdk.Range{Start: pos(r.Start), End: pos(r.End + 1)}}
				if !known {
					p.Issue = "No matching local declaration for the resolved parameter type"
				}
				out.Parameters = append(out.Parameters, p)
			}
			return nil
		}
		for _, fn := range doc.Items {
			if err := inspect(fn); err != nil {
				return out, err
			}
		}
		out.Coverage = append(out.Coverage, sdk.Coverage{Path: doc.Filename, Status: "verified", Message: "Swift compiler inspected parameter types"})
	}
	return out, nil
}
