// Package swiftui turns project membership, SwiftSyntax facts and optional
// SourceKit definitions into independent, per-scan evidence for the WASI rule.
package swiftui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/rxtech-lab/flowcylint/sdk/v1/swiftfacts"
)

type Client struct {
	helper   string
	lock     chan struct{}
	sessions map[string]*session
}

func New() *Client {
	binary, _ := os.Executable()
	return &Client{helper: filepath.Join(filepath.Dir(binary), "flowcylint-swift"), lock: make(chan struct{}, 1), sessions: make(map[string]*session)}
}

func (c *Client) SetHelper(path string) { c.helper = path }

func (c *Client) Close() {
	c.lock <- struct{}{}
	defer func() { <-c.lock }()
	for key, s := range c.sessions {
		s.Close()
		delete(c.sessions, key)
	}
}

type request struct {
	configuration string
	Files         []string `json:"files"`
	Target        string   `json:"target"`
	Project       string   `json:"project"`
	Excluded      []string `json:"excluded"`
}

func buildSettings(ctx context.Context, root, scheme string, req *request) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() && strings.HasSuffix(entry.Name(), ".xcodeproj") {
			if req.Project != "" {
				return fmt.Errorf("multiple .xcodeproj files, inspect one project root at a time")
			}
			req.Project = entry.Name()
		}
	}
	if req.Project == "" {
		return nil
	}
	args := []string{"-project", req.Project, "-showBuildSettings", "-json", "-disableAutomaticPackageResolution", "-skipPackageUpdates"}
	if scheme != "" {
		args = append(args, "-scheme", scheme)
	} else {
		args = append(args, "-alltargets")
	}
	cmd := exec.CommandContext(ctx, "xcodebuild", args...)
	cmd.Dir = root
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("xcodebuild build settings: %s", e.Stderr)
		}
		return fmt.Errorf("xcodebuild build settings: %w", err)
	}
	var settings []struct {
		Target        string
		BuildSettings map[string]any
	}
	if err = json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("decode xcodebuild settings: %w", err)
	}
	// Xcode can repeat the same target in -alltargets output.
	for _, item := range settings {
		if len(settings) > 1 && item.BuildSettings["PRODUCT_TYPE"] != "com.apple.product-type.application" {
			continue
		}
		cfg := fmt.Sprint(item.BuildSettings["CONFIGURATION"], "/", item.BuildSettings["SDKROOT"], "/", item.BuildSettings["SWIFT_ACTIVE_COMPILATION_CONDITIONS"])
		if req.Target != "" {
			if req.Target != item.Target || req.configuration != cfg {
				return fmt.Errorf("select an Xcode scheme with one active application target")
			}
			continue
		}
		req.Target = item.Target
		req.configuration = cfg
		switch value := item.BuildSettings["EXCLUDED_SOURCE_FILE_NAMES"].(type) {
		case string:
			req.Excluded = append(req.Excluded, strings.Fields(value)...)
		case []any:
			for _, name := range value {
				if pattern, ok := name.(string); ok {
					req.Excluded = append(req.Excluded, pattern)
				}
			}
		}
	}
	if req.Target == "" {
		return fmt.Errorf("select a scheme with one active application target")
	}
	return nil
}

func (c *Client) Collect(ctx context.Context, root, scheme string, files []string, useLSP bool) (json.RawMessage, error) {
	req := request{Files: []string{}, Excluded: []string{}}
	for _, file := range files {
		if filepath.IsLocal(file) && strings.HasSuffix(file, ".swift") {
			req.Files = append(req.Files, file)
		}
	}
	if _, err := os.Stat(c.helper); err != nil {
		return nil, fmt.Errorf("SwiftUI inspection requires the matching flowcylint-swift macOS helper: %w", err)
	}
	if err := buildSettings(ctx, root, scheme, &req); err != nil {
		return nil, err
	}
	input, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, c.helper)
	cmd.Dir = root
	cmd.Stdin = bytes.NewReader(input)
	data, err := cmd.Output()
	if err != nil {
		if e, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("flowcylint-swift failed: %s", e.Stderr)
		}
		return nil, fmt.Errorf("flowcylint-swift failed: %w", err)
	}
	var graph swiftfacts.Graph
	if err = json.Unmarshal(data, &graph); err != nil {
		return nil, fmt.Errorf("decode flowcylint-swift facts: %w", err)
	}
	if graph.Version != 1 {
		return nil, fmt.Errorf("unsupported flowcylint-swift format %d, expected 1", graph.Version)
	}
	// Never consult the session pool when disabled. No graph, reference,
	// lookup or transitive resolution is retained across scans.
	pending := resolveLocal(&graph)
	if useLSP && len(pending) > 0 {
		lookup, cancel := context.WithTimeout(ctx, 6*time.Second)
		defer cancel()
		c.resolveLSP(lookup, root, req.Project+"\n"+req.Target+"\n"+scheme+"\n"+req.configuration, pending)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return json.Marshal(graph)
}

type lookup struct {
	ref        *swiftfacts.Reference
	candidates []swiftfacts.Site
}

func resolveLocal(graph *swiftfacts.Graph) []lookup {
	models, views := make(map[string][]swiftfacts.Site), make(map[string][]swiftfacts.Site)
	for _, m := range graph.Models {
		models[m.Name] = append(models[m.Name], m.Site)
	}
	for _, view := range graph.Views {
		d := view.Declaration
		views[d.Name] = append(views[d.Name], d.Site)
	}
	var pending []lookup
	link := func(ref *swiftfacts.Reference, table map[string][]swiftfacts.Site) {
		ref.Target, ref.Source = nil, ""
		qualifier, name, qualified := strings.Cut(ref.Name, ".")
		if !qualified {
			name = ref.Name
		}
		sites := table[name]
		for _, site := range sites {
			if site.Module == ref.Site.Module && (!qualified || qualifier == site.Module) {
				if ref.Target != nil {
					ref.Target = nil
					break
				}
				ref.Target = &site
			}
		}
		if ref.Target != nil {
			ref.Source = "helper"
		} else if len(sites) > 0 {
			pending = append(pending, lookup{ref, sites})
		}
	}
	edges := func(list []swiftfacts.Edge) {
		for i := range list {
			link(&list[i].View, views)
			for j := range list[i].Scope.Writes {
				link(&list[i].Scope.Writes[j], models)
			}
		}
	}
	for _, root := range graph.Roots {
		edges(root.Edges)
	}
	for _, view := range graph.Views {
		for i := range view.Reads {
			link(&view.Reads[i].Model, models)
		}
		edges(view.Edges)
	}
	return pending
}
