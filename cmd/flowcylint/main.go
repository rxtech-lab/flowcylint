package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/charmbracelet/x/term"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/engine"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"github.com/rxtech-lab/flowcylint/internal/protocol"
	"github.com/rxtech-lab/flowcylint/internal/tui"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"time"
)

var version = "dev"
var commit = "unknown"

func main() {
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "flowcylint:", err)
		code = 2
	}
	os.Exit(code)
}
func run(args []string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("usage: flowcylint check | tui | serve --stdio | version | policy | registry")
	}
	rules, hash, err := catalog.Load()
	if err != nil {
		return 2, err
	}
	info := map[string]any{"version": version, "commit": commit, "catalog": hash, "target": runtime.GOOS + "-" + runtime.GOARCH, "protocol": 1, "factVersion": 1}
	enc := json.NewEncoder(os.Stdout)
	if args[0] == "version" || args[0] == "--version" {
		return 0, enc.Encode(info)
	}
	store, err := policy.New(rules)
	if err != nil {
		return 2, err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if args[0] == "registry" {
		return registryCommand(ctx, store, args[1:], enc)
	}
	var q engine.Query
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	f.StringVar(&q.Root, "root", ".", "workspace directory")
	f.BoolVar(&q.ProjectOnly, "project-only", false, "ignore personal settings")
	f.StringVar(&q.Scope, "scope", "project", "global or project settings")
	f.StringVar(&q.Scheme, "scheme", "", "active Xcode scheme")
	f.BoolVar(&q.UseGitignore, "use-gitignore", false, "exclude files matched by .gitignore")
	f.BoolVar(&q.Changed, "changed", false, "inspect working changes and dependents")
	stdio := f.Bool("stdio", false, "use standard input and output")
	format := f.String("format", "text", "text or json")
	asJSON := f.Bool("json", false, "emit JSON")
	timeout := f.Duration("timeout", 150*time.Second, "overall deadline")
	perRule := f.Duration("rule-timeout", 0, "per-rule deadline")
	if err = f.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 2, err
	}
	q.Paths = f.Args()
	if *perRule > 0 {
		q.TimeoutMS = max(1, int(perRule.Milliseconds()))
	}
	if args[0] == "policy" {
		p, err := store.ResolveContext(ctx, q.Params)
		if err != nil {
			return 2, err
		}
		return 0, enc.Encode(p)
	}
	e, err := engine.New(ctx, store, 1)
	if err != nil {
		return 2, err
	}
	defer e.Close()
	switch args[0] {
	case "serve":
		if !*stdio {
			return 2, errors.New("serve requires --stdio")
		}
		return 0, protocol.Serve(ctx, e, os.Stdin, os.Stdout, info)
	case "tui":
		stop()
		return 0, tui.Run(e, q)
	case "check":
		ctx, cancel := context.WithTimeout(ctx, *timeout)
		defer cancel()
		r, err := scan(ctx, e, q, !*asJSON && *format == "text")
		if err != nil {
			return 2, err
		}
		if *asJSON || *format == "json" {
			return r.ExitCode, enc.Encode(r)
		}
		if *format != "text" {
			return 2, errors.New("format must be text or json")
		}
		for _, f := range r.Findings {
			fmt.Printf("%s:%d:%d %s [%s] %s %s\n", f.Path, f.Range.Start.Line+1, f.Range.Start.Character+1, f.Severity, f.Rule, f.Message, strings.Join(f.Route, " → "))
		}
		for _, c := range r.Coverage {
			fmt.Printf("%s:%d:%d %s [%s] %s %s\n", c.Path, c.Range.Start.Line+1, c.Range.Start.Character+1, c.Status, c.Rule, c.Message, strings.Join(c.Route, " → "))
		}
		fmt.Printf("%s, %d findings, %d coverage records\n", engine.ScannedFiles(r.FilesScanned), len(r.Findings), len(r.Coverage))
		return r.ExitCode, nil
	default:
		return 2, fmt.Errorf("unknown command %q", args[0])
	}
}

func scan(ctx context.Context, e *engine.Engine, q engine.Query, showProgress bool) (engine.Report, error) {
	var width int
	if showProgress && term.IsTerminal(os.Stderr.Fd()) {
		q.OnProgress = func(p engine.Progress) {
			line := p.String()
			fmt.Fprintf(os.Stderr, "\r%-*s", width, line)
			width = len([]rune(line))
		}
	}
	r, err := e.Scan(ctx, q, nil)
	if width > 0 {
		fmt.Fprintln(os.Stderr)
	}
	return r, err
}
