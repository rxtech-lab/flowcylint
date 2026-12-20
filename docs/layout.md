# File layout and project naming

Enable these rules in `.flowcycode/lint.yaml`. The default file limit for a folder is 20. It counts immediate files only. The following policy checks all folders below `src`, requires a README and at least one test, and sets independent filename and folder conventions.

```yaml
schemaVersion: 1
rules:
  max-folder-files:
    enabled: true
    options:
      maxFiles: 20
      include:
      - src/**
  layout:
    enabled: true
    options:
      allowedTrees:
      - src
      - tests
      - README.md
      - .flowcycode
      - go.mod
      - go.sum
      requiredFiles:
      - README.md
      - tests/**/*_test.go
  naming:
    enabled: true
    options:
      files: any
      folders: kebab-case
      presets:
        typescript:
          components: PascalCase
          folders: kebab-case
        javascript:
          files: camelCase
          tests: kebab-case
        swift:
          folders: PascalCase
      overrides:
      - path: src/**
        folders: snake_case
      - path: src/internal/**
        folders: lowercase
```

Paths use project-relative slashes. In glob patterns, `*` matches one path segment and `**` can span directories. A bare folder in `allowedTrees` allows descendants. Empty lists impose no requirement. Files excluded by project policy, `.gitignore`, or by the rule's `include`/`exclude` filters do not satisfy `requiredFiles`.

## Naming

The nearest manifest determines the owning tree. Choose project defaults with `files` and `folders`, refine language and framework conventions with `presets`, then apply each matching override in order. In any layer, a `components` or `tests` value is more specific than `files`. Styles are `any`, `lowercase`, `snake_case`, `kebab-case`, `camelCase`, and `PascalCase`. Each finding gives the suggested spelling and winning setting. Naming diagnostics never rename files.

| Preset | Identified by | Built-in behavior |
| --- | --- | --- |
| `go` | `go.mod` | Lowercase package folders, kebab-case direct children of `rules/`, snake_case source stems, preserved platform and test suffixes |
| `swift` | `Package.swift`, Xcode project | PascalCase source stems, `Type+Extension.swift`, literal declared targets, asset catalogs and localization folders |
| `typescript` | `tsconfig.json`, TypeScript dependency | camelCase modules, PascalCase TSX components, preserved declaration suffixes |
| `javascript` | `package.json`, `jsconfig.json` | camelCase modules, PascalCase JSX components, test and tool config suffixes |
| `python` | `pyproject.toml`, `setup.py`, `setup.cfg`, `Pipfile` | snake_case modules, namespace folders under `src`, declared package and `__init__.py` package folders |

JS/TS files may coexist in one project. Next.js special names such as `[slug]` are recognized in the app and pages trees of packages declaring a Next dependency. Adding a standalone script does not change its folder's convention. Fixed names such as `Package.swift`, Next route segments, and `__main__.py` are preserved. Manifest inspection is static and cannot infer dynamically computed target names.

## Reviewing a split

A folder count is available independently from a split. The review action appears when a read-only check of the immediate folder, module declaration and up to 8 MiB of sibling Go sources can enumerate the edits. If any immediate file was excluded or filtered out, the finding shows the count without offering a move. Opening the review runs full validation. The first split provider supports Go modules containing independent function files. The preview lists the exact moves, new import, and source edits. Functions move to a new `helpers` package with forwarding functions in `flowcy_helpers.go` to keep existing callers working. This pattern requires no manifest changes. The split must fit the parent and new package within the requested limit.

Review uses the current module on disk including untracked files. An isolated copy must pass an offline `go build -mod=readonly -buildvcs=false ./...` with cgo disabled. This requires a local Go toolchain and all necessary dependencies cached. Review skips tests, generated or platform-specific functions, methods, generic declarations and files with imports. It rejects references to declarations in other files and checks for shadowed Go builtins so the move cannot silently rebind a call. It declines modules over 128 MiB, symlinks, replacement directives, and destination collisions.

Closing the review makes no changes. Applying recomputes the proposal, confirms its revision, repeats the isolated build, and checks the working copy again. The runner creates destinations exclusively before removing matching originals. If a move fails, the runner restores removed originals and cleans up its own creations. If concurrent edits prevent restoration, it retains the generated files and reports the recovery error.
