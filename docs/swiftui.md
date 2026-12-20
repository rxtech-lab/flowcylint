# SwiftUI environment inspection

On macOS, build the runner and its sibling helper with `make all`. Place both binaries in the same directory when installing manually. The helper embeds the Swift parser at build time. Xcode projects need Xcode and a locally resolvable package graph.

Enable the rule in `.flowcycode/lint.yaml` and select a scheme for projects with multiple apps.

```yaml
schemaVersion: 1
scheme: Example
rules:
  swiftui-missing-environment:
    enabled: true
    severity: error
    options:
      useLsp: false
```

Run `flowcylint check --project-only --json`. A missing model produces a finding at the first use of its property, with one route per affected root. A verified coverage record states whether the supplier was present or missing. An unresolved route or unavailable helper yields exit code 2 and keeps independent results. Ranges are zero-based, end-exclusive UTF-16 coordinates. Even a scan limited to an ancestor path recomputes the Swift graph.

## Evidence and scope

* The adapter asks Xcode for build settings. The helper reads the selected target's Sources phase, synchronized groups, membership exceptions and excluded filenames. Use one top-level Xcode project per scan. Without an Xcode project, the helper treats distinct `Sources/<module>` trees as separate modules and remaining files as one module.
* The parser recognizes top-level observable classes, SwiftUI app and view structs, AppKit and UIKit view representables, standard scene builders, `#Preview`, direct view construction and visible view-returning members in the same declaration. A one-argument typed `.environment(...)` follows its modified subtree. A modifier on a child cannot supply a read in the parent. Optional typed bindings and key-path environment values are excluded.
* A direct injection inside an unknown modifier still reaches its view. An injection outside that modifier leaves the read unresolved unless another supplier is present inside. If a required property is read only in a conditional branch, the helper reports uncertainty for a missing supplier. When the property is also used unconditionally, the first unconditional use anchors the finding.
* The analysis resolves unique same-module names from the current source inventory. With `useLsp` enabled (the default), ambiguous or cross-module references with candidate declarations can be checked using SourceKit-LSP. The server must offer definition lookup and return a unique matching source location. The process is reused within a workspace and scheme. Disabling the option bypasses definition lookups for this rule, including warm sessions. The separate `lsp-swift` rule can still request diagnostics if enabled. The guest also checks provenance on every edge, write, and read.
* Opaque wrappers, unknown identities, ambiguous conditional paths, recursive routes, malformed syntax and traversal limits can leave coverage unresolved. The parser does not type-check arbitrary Swift, expand project macros, evaluate compile conditions, track all lexical shadowing or model dynamic builders. Extensions, generated declarations and external dependencies outside the inventory can leave routes undiscovered.

## Fixture

With XcodeGen installed, run `python3 rules/swiftui-missing-environment/testdata/check.py bin/flowcylint`. It copies the runner and helper into a new directory, builds the explicit Fixture scheme with fresh DerivedData, exercises CLI and stdio scans, and checks that a missing helper gives an actionable failure. A deterministic, framed test server provides the foreign declaration and records requests across enabled and disabled scans. No live SourceKit index is required for this test.
