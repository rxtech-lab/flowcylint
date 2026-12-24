package engine

import (
	"context"
	"fmt"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/adapters/boundaries"
	"github.com/rxtech-lab/flowcylint/internal/adapters/code"
	"github.com/rxtech-lab/flowcylint/internal/adapters/lsp"
	"github.com/rxtech-lab/flowcylint/internal/adapters/native"
	"github.com/rxtech-lab/flowcylint/internal/adapters/roots"
	"github.com/rxtech-lab/flowcylint/internal/adapters/swiftui"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"github.com/rxtech-lab/flowcylint/internal/split"
	"github.com/rxtech-lab/flowcylint/internal/wasm"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Query struct {
	policy.Params
	OnProgress func(Progress) `json:"-"`

	FS           fs.FS    `json:"-"`
	ScanID       string   `json:"scanId"`
	Scheme       string   `json:"scheme"`
	UseGitignore bool     `json:"useGitignore,omitempty"`
	Changed      bool     `json:"changed"`
	Paths        []string `json:"paths"`
	TimeoutMS    int      `json:"timeoutMs"`
}

// Progress counts enabled rules that have finished, including those that
// reported incomplete coverage. Rule names the rule currently being checked.
type Progress struct {
	Completed, Total int
	FilesScanned     int
	Rule             string
}

// ScannedFiles formats the shared workspace count before per-rule filters.
func ScannedFiles(n int) string {
	if n == 1 {
		return "1 file scanned"
	}
	return fmt.Sprintf("%d files scanned", n)
}

func (p Progress) String() string {
	if p.Total == 0 {
		return "No enabled rules"
	}
	unit := "rules"
	if p.Total == 1 {
		unit = "rule"
	}
	label := fmt.Sprintf("%3d%% · %d/%d %s · %s", 100*p.Completed/p.Total, p.Completed, p.Total, unit, ScannedFiles(p.FilesScanned))
	if p.Rule != "" {
		return label + " · " + p.Rule
	}
	return label
}

type Report struct {
	sdk.Output
	FilesScanned int    `json:"-"`
	ScanID       string `json:"scanId"`
	ExitCode     int    `json:"exitCode"`
}
type Engine struct {
	Store policy.Store
	host  *wasm.Host
	swift *swiftui.Client
}

func New(ctx context.Context, s policy.Store, slots int) (*Engine, error) {
	h, err := wasm.New(ctx, slots)
	if err != nil {
		return nil, err
	}
	return &Engine{s, h, swiftui.New()}, nil
}
func (e *Engine) Close() { e.swift.Close(); e.host.Close() }
func (e *Engine) Scan(ctx context.Context, q Query, emit func(sdk.Finding)) (Report, error) {
	rep := Report{ScanID: q.ScanID, Output: sdk.Output{Findings: []sdk.Finding{}, Coverage: []sdk.Coverage{}}}
	var (
		subFS   fs.FS
		relRoot string
		root    string
		err     error
	)
	if q.FS != nil {
		relRoot = cleanFSPath(q.Root)
		if !fs.ValidPath(relRoot) {
			return rep, fmt.Errorf("invalid virtual root %q", q.Root)
		}
		info, statErr := fs.Stat(q.FS, relRoot)
		if statErr != nil {
			return rep, statErr
		}
		if !info.IsDir() {
			return rep, fmt.Errorf("%s is not a directory", relRoot)
		}
		subFS, err = fs.Sub(q.FS, relRoot)
		if err != nil {
			return rep, err
		}
		q.Root = relRoot
		q.Params.FS = subFS
	} else {
		root, err = filepath.Abs(q.Root)
		if err != nil {
			return rep, err
		}
		if err = validateRoot(root); err != nil {
			return rep, err
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return rep, err
		}
		q.Root = root
	}
	p, err := e.Store.ResolveContext(ctx, q.Params)
	if err != nil {
		return rep, err
	}
	if q.Scheme == "" {
		q.Scheme = p.Scheme
	}
	selected := changes(ctx, root, q.Paths, q.Changed && subFS == nil)
	if selected != nil && len(selected) == 0 && ctx.Err() == nil {
		return rep, nil
	}
	// Prune ignored subtrees before opening files or discovering roots when
	// every enabled rule agrees. Mixed policies filter each rule separately.
	forceGitignore := q.UseGitignore || p.UseGitignore
	needGitignore, applyGitignore := forceGitignore, true
	var progress Progress
	for _, r := range p.Catalog {
		cfg := p.Effective[r.ID]
		if !cfg.Enabled {
			continue
		}
		progress.Total++
		if forceGitignore || cfg.Options["useGitignore"] == true {
			needGitignore = true
		} else {
			applyGitignore = false
		}
	}
	reportProgress := func(rule string) {
		if q.OnProgress != nil && ctx.Err() == nil {
			progress.Rule = rule
			q.OnProgress(progress)
		}
	}
	reportProgress("")
	var gi *gitignore
	if needGitignore {
		if subFS != nil {
			gi = newGitignoreFS(q.FS, relRoot)
		} else {
			gi = newGitignore(root)
		}
	}
	var (
		all      sdk.Input
		problems []sdk.Coverage
	)
	countLines := slices.ContainsFunc(p.Catalog, func(r catalog.Rule) bool {
		return p.Effective[r.ID].Enabled && slices.Contains(r.Facts, "file.lines")
	})
	opts := inventoryOptions{countLines: countLines}
	if q.OnProgress != nil && progress.Total > 0 {
		opts.onBatch = func(n int) {
			progress.FilesScanned = n
			reportProgress("")
		}
	}
	if subFS != nil {
		all, problems = inventoryFS(ctx, subFS, p.Exclude, gi, applyGitignore, opts)
	} else {
		all, problems = inventory(ctx, root, p.Exclude, gi, applyGitignore, opts)
	}
	rep.FilesScanned = len(all.Files)
	if opts.onBatch != nil && progress.FilesScanned != rep.FilesScanned {
		opts.onBatch(rep.FilesScanned)
	}
	if applyGitignore {
		gi = nil // Already filtered during inventory.
	}
	rep.Coverage = append(rep.Coverage, problems...)
	if subFS != nil {
		all.Roots = roots.DiscoverFS(subFS, all.Files)
	} else {
		all.Roots = roots.Discover(root, all.Files)
	}
	for _, r := range p.Catalog {
		cfg := p.Effective[r.ID]
		if !cfg.Enabled {
			continue
		}
		reportProgress(r.ID)
		timeout := 30 * time.Second
		if r.ID == "swiftui-missing-environment" {
			timeout = 120 * time.Second
		}
		if q.TimeoutMS > 0 {
			timeout = time.Duration(q.TimeoutMS) * time.Millisecond
		}
		ruleCtx, cancel := context.WithTimeout(ctx, timeout)
		out, err := e.evaluate(ruleCtx, r, q, subFS, all, p, gi)
		cancel()
		if err != nil {
			out.Coverage = append(out.Coverage, sdk.Coverage{Path: ".", Status: "unresolved", Message: err.Error()})
		}
		for _, c := range out.Coverage {
			c.Rule = r.ID
			rep.Coverage = append(rep.Coverage, c)
		}
		for _, f := range out.Findings {
			// Scope file-local diagnostics. Graphs and structure use a full snapshot
			// so ancestor and module edits cannot hide downstream findings.
			if selected != nil && (r.ID == "max-file-lines" || r.ID == "max-folder-files" || r.ID == "naming") && !selected[f.Path] {
				continue
			}
			f.Rule = r.ID
			f.Severity = cfg.Severity
			if !p.Accept(&f) {
				continue
			}
			if f.Severity == "error" {
				rep.ExitCode = 1
			}
			rep.Findings = append(rep.Findings, f)
			if emit != nil {
				emit(f)
			}
		}
		progress.Completed++
	}
	if progress.Total > 0 {
		reportProgress("")
	}
	for _, c := range rep.Coverage {
		if c.Status == "unresolved" {
			rep.ExitCode = 2
		}
	}
	if ctx.Err() != nil {
		rep.ExitCode = 2
		rep.Coverage = append(rep.Coverage, sdk.Coverage{Rule: "workspace", Path: ".", Status: "unresolved", Message: ctx.Err().Error()})
	}
	return rep, nil
}
func (e *Engine) evaluate(ctx context.Context, rule catalog.Rule, q Query, subFS fs.FS, all sdk.Input, p policy.Policy, gi *gitignore) (sdk.Output, error) {
	var out sdk.Output
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	options := p.Effective[rule.ID].Options
	input, err := selectFiles(all, options, gi)
	if err != nil {
		return out, err
	}
	if slices.Contains(rule.Facts, "file.content") {
		contentFS := subFS
		if contentFS == nil {
			root, err := os.OpenRoot(q.Root)
			if err != nil {
				return out, err
			}
			defer root.Close()
			contentFS = root.FS()
		}
		if err := loadContent(ctx, contentFS, input.Files); err != nil {
			return out, err
		}
	}
	switch rule.ID {
	case "dead-code":
		if subFS != nil {
			return out, fmt.Errorf("%s requires an OS directory root", rule.ID)
		}
		input.Facts, err = collectDeadCode(ctx, q.Root, input, p)
	case "boundaries":
		if subFS != nil {
			return out, fmt.Errorf("%s requires an OS directory root", rule.ID)
		}
		input.Facts, err = boundaries.Collect(ctx, q.Root, input)
	case "layout":
		if subFS != nil {
			input.Facts, err = code.ConfigurationFS(ctx, subFS, input)
		} else {
			input.Facts, err = code.Configuration(ctx, q.Root, input)
		}
	case "swiftui-missing-environment":
		var files []string
		for _, f := range input.Files {
			if strings.HasSuffix(f.Path, ".swift") {
				files = append(files, f.Path)
			}
		}
		if len(files) == 0 {
			return out, nil
		}
		if subFS != nil {
			return out, fmt.Errorf("%s requires an OS directory root", rule.ID)
		}
		input.Facts, err = e.swift.Collect(ctx, q.Root, q.Scheme, files, options["useLsp"] == true)
	case "native":
		if subFS != nil {
			return out, fmt.Errorf("%s requires an OS directory root", rule.ID)
		}
		input.Facts, err = native.Collect(ctx, q.Root, input)
	case "go-structure":
		if subFS != nil {
			input.Facts, err = code.CollectFS(ctx, subFS, input)
		} else {
			input.Facts, err = code.Collect(ctx, q.Root, input)
		}
	default:
		if rule.Diagnostics != nil {
			if subFS != nil {
				return out, fmt.Errorf("%s requires an OS directory root", rule.ID)
			}
			input.Facts, err = lsp.Collect(ctx, q.Root, input, rule.Diagnostics)
		}
	}
	if err != nil {
		return out, fmt.Errorf("collecting facts: %w", err)
	}
	out, err = e.host.Call(ctx, rule.ID, rule.Module, input)
	if err != nil {
		return sdk.Output{}, err
	}
	if err := validateOutput(out); err != nil {
		return sdk.Output{}, err
	}
	if rule.ID == "max-folder-files" && len(out.Findings) > 0 && subFS == nil {
		// A review must never move files the user excluded from this count.
		counted := make(map[string]bool, len(input.Files))
		for _, f := range input.Files {
			counted[f.Path] = true
		}
		limit := int(options["maxFiles"].(float64))
		for i, f := range out.Findings {
			eligible := split.CanReviewFiles(ctx, q.Root, f.Path, limit, counted)
			out.Findings[i].CanReviewSplit = &eligible
		}
	}
	return out, err
}
