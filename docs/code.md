# Optional code checks

All code rules start disabled. Choose the subset needed by your project and use the same project policy for local scans and CI.

```yaml
schemaVersion: 1
rules:
  go-structure:
    enabled: true
    severity: warning
    options:
      include:
      - internal/**/*.go
      maxFunctionLines: 80
      maxNesting: 4
      maxParameters: 5
      duplicateLines: 15
      publicComments: true
      unexplainedSuppressions: true
      settingsLoaders:
      - internal/config/**
      forbiddenImports:
      - example.org/legacy/**
      interfacePackages:
      - example.org/app/storage
      runtimeCycles: true
  native:
    enabled: true
    severity: error
    options:
      languages:
      - go
      - python
      - javascript
      - typescript
      - swift
      checks:
      - golangci-lint/errcheck
      - ruff/F401
      - eslint/no-debugger
      - swiftlint/unused_import
  layout:
    enabled: true
    options:
      requiredKeys:
      - path: config.json
        keys:
        - database.host
        - mode
```

## Go structure

The Go parser skips generated sources. A numeric threshold of zero disables that check. The built-in thresholds are 30 top-level declarations, 100 function lines, 5 nested blocks, 12 branches and 6 parameters. Branches include conditions, loops and case clauses. Optional `duplicateLines` compares exact function bodies across included files. No automatic refactor is applied.

- `publicComments` checks documentation on exported declarations outside tests. `primaryType` compares the first exported type with the filename stem, ignoring underscores and case.
- `magicNumbers` flags numeric literals inside production function bodies. It skips zero, one, declarations, comparisons, indexes, slices and array types. Review context before raising severity.
- `unexplainedSuppressions` expects a reason after a second `//` in a `//nolint` directive.
- `settingsLoaders` contains allowed project-relative file globs for direct, package-qualified calls to `os.Getenv` and `os.LookupEnv`, including import aliases and package-level initializers. `forbiddenImports` matches Go import paths.
- `interfacePackages` matches import paths at named boundaries. For direct package-qualified parameters, the checker uses compiler exports to distinguish concrete dependencies with methods from interfaces and methodless values. Ordinary constructor functions named `New` or `NewType` with return values, test files, and nested collection types are outside this check.
- `runtimeCycles` reports non-test import cycles identified by Go. Both graph checks require the local Go toolchain and a module, use the active platform, and query `go list` with read-only modules and downloads disabled. Missing dependencies and unavailable type evidence are reported in coverage.

The layout rule's `requiredKeys` checks literal JSON file paths and dot-separated object keys. It checks presence, so a present `null` counts. Invalid JSON gives unresolved coverage. Configuration values stay on the host.

## Native tools

Install the selected tools on the runner's `PATH`. Providers run with the owning project as working directory. Use native checks only in trusted workspaces because project configuration and plugins may execute code. The runner disables built-in autofix in golangci-lint and Ruff, and does not install missing tools.

| Language | Provider | Verified sample |
| --- | --- | --- |
| Go | golangci-lint 2 | `golangci-lint/govet` self-assignment |
| Swift | SwiftLint | `swiftlint/trailing_whitespace` |
| TypeScript and JavaScript | ESLint 9 | `eslint/no-debugger` |
| Python | Ruff | `ruff/F401` unused import |

The native rule defaults to all supported languages in the workspace. An empty `checks` list accepts all diagnostics emitted by the configured linters. Filter using exact provider/check names or `provider/*`. A filter never enables a check disabled by native configuration. Configure TypeScript parsing in ESLint. If another enabled rule covers the same issue, narrow the provider filter to avoid duplicate reports. Native diagnostics inherit the policy severity for `native`. A missing tool or failed invocation gives unresolved coverage. The adapter normalizes project-relative paths and zero-based UTF-16 coordinates.

Semantic duplication, inferred timeout requirements and ownership-based resource-leak checks are outside the current scope.

## Named boundaries

Enable `boundaries` for selected Swift, Python, TypeScript or JavaScript source files. For Go, use `go-structure.interfacePackages`. This example checks function and method names starting with `handle` or `send`, excluding a factory.

```yaml
schemaVersion: 1
rules:
  boundaries:
    enabled: true
    options:
      include:
      - Sources/API/**/*.swift
      - views/**/*.py
      - web/src/**/*.ts
      - web/src/**/*.js
      functions:
      - handle*
      - send*
      exemptFunctions:
      - senderFactory
```

The defaults include all files and named functions. Scope the rule to the intended API and its type declarations. The providers examine direct parameters, skip constructors and allow ordinary data types without methods. Use `exemptFunctions` for additional factories and composition code. Unresolved evidence appears in coverage and yields exit 2.

- **Swift** uses `swiftc` with a JSON AST dump. The compiler must support this format. Each folder's selected Swift files must type-check together with the default SDK. Protocols and concrete declarations with directly declared methods are matched through the compiler's parameter type identity. External modules and more complex type expressions may require additional evidence. This check is independent of the Xcode-aware SwiftUI helper.
- **Python** uses Python 3.8 or later to parse syntax without importing project files. Local classes inheriting directly from `typing.Protocol` or `abc.ABC` are allowed. The check flags simple local classes with methods. Unannotated dependencies, imported types without local declarations, and unsupported inheritance or decorators are unresolved. Variadic parameters are outside this check.
- **TypeScript and JavaScript** use Node.js and the TypeScript package resolved from the owning project or `NODE_PATH`. Use trusted workspaces, since the installed compiler is loaded as code. The compiler inspects named function and method declarations including JavaScript with JSDoc. Structural parameter types are allowed. Unions and intersections are accepted when each constituent is safe. Mixed or uncertain dependencies remain unresolved. Concrete class parameters with methods produce a finding. An untyped JavaScript parameter with no reliable inference remains unresolved. Arrow functions and constructor parameters are outside the check.
