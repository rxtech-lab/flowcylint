# flowcylint

Run the same project checks from the command line, the terminal editor, CI, and RxCode. Start with file length, then enable folder limits, naming conventions, SwiftUI environment checks, or language-specific tools as needed. Each scan reports both **findings** and **coverage**, so you can see which checks lacked enough evidence to finish.

## Quick start

Download the zip for your operating system and processor from [GitHub Releases](https://github.com/rxtech-lab/flowcylint/releases/latest). Extract the archive before running `flowcylint version`. On macOS, keep `flowcylint-swift` beside the runner.

In RxCode, open a project's lint settings and choose **Download from GitHub**. RxCode downloads the compatible macOS archive, verifies the release signature and checksum, and checks both executables before switching versions. Choose **Update to Latest** to check for a newer compatible release.

## Find and install rules

Browse the [rule registry](https://lint.flowcy.dev) to inspect inputs, download a WebAssembly module or try a portable rule on virtual files. In RxCode, open **Rule Registry…** in lint settings to search, add a source or install a rule in the selected scope.

From a project directory, run these commands to search the official registry and pin a rule in the project policy.

```sh
flowcylint registry search --query naming
flowcylint registry install --rule naming
flowcylint check
```

Bundled rules work offline. When a saved policy needs a missing plugin, the runner fetches and caches it automatically. The [plugin guide](docs/plugins.md) covers GitHub releases, custom registries, the public SDK and a working example.

## Build from source

From the `flowcy-lint` directory, use Go **1.26.3** and Make. On macOS, `make all` also builds the Swift helper with Swift 6.2 or later. Use `make runner` for the Go executable alone.

```sh
make all
./bin/flowcylint version
./bin/flowcylint check --project-only
```

The last command checks this repository with [its own policy](.flowcycode/lint.yaml). To check another workspace, set `project` to its root. You can run these commands without creating a policy file.

```sh
project=/path/to/your/project
./bin/flowcylint check --root "$project"
./bin/flowcylint tui --root "$project"
```

By default, only `max-file-lines` runs. It accepts 400 physical lines and flags the 401st. Blank lines and a final line without a newline count. The scanner skips symlinks, version-control metadata, common dependency directories and build output.

## Share a policy

Save this example as `.flowcycode/lint.yaml` in the project you want to check. It limits Go and Swift files to 400 lines, counts direct files in each folder under `internal`, and skips generated code.

```yaml
schemaVersion: 1
useGitignore: true
exclude: ["**/generated/**"]
rules:
  max-file-lines:
    severity: error
    options:
      maxLines: 400
      include: ["**/*.go", "**/*.swift"]
      exclude: ["**/*_test.go"]
  max-folder-files:
    enabled: true
    severity: error
    options:
      maxFiles: 20
      include: ["internal/**"]
      useGitignore: true
```

For example, with 21 files in `internal/orders`, the folder rule reports the measured count and the limit. Files in `internal/orders/archive` count toward that subfolder's own limit.

New policies use YAML. Existing `.yml` and `.json` files keep their extension and format on save. Keep just one file per scope. For example, rename `lint.json` to `lint.yaml` before editing it as YAML. Saving through either editor rewrites formatting and discards YAML comments.

Settings resolve from catalog defaults, then personal settings, then project settings. **Inherit** removes the selected override. For example, inheriting a rule's status preserves its custom limit. Personal settings live in `flowcylint/config.yaml` under the OS user configuration directory, which is `~/Library/Application Support` on macOS. Use `--project-only` in CI to skip personal settings.

```sh
./bin/flowcylint policy --root "$project"
./bin/flowcylint check --root "$project" --project-only --json
./bin/flowcylint check --root "$project" --changed
./bin/flowcylint check --root "$project" --use-gitignore
```

- `policy` shows the catalog, option schemas, effective values and their sources.
- `--changed` uses Git to find tracked changes, untracked files and both sides of moves. Graph checks use a full snapshot. Changes to policy, `.gitignore` or root manifests trigger a full scan.
- Every rule honors Git ignores by default. The runner loads [bundled patterns](internal/engine/defaults.gitignore) for toolchains, checkouts, caches and generated output first, then `.git/info/exclude` and repository `.gitignore` files. A later negation such as `!example.min.js` can restore a bundled match. The scanner still skips built-in directories such as `.git` and `node_modules`.
- Set `options.useGitignore: false` to opt one rule out of bundled and repository patterns. Top-level `useGitignore: false` opts out rules that inherit the default. Top-level `useGitignore: true` or `--use-gitignore` forces filtering for every rule.
- File length and folder size also exclude dependency lockfiles, Xcode project files and string catalogs. Set a rule’s `options.exclude` to replace its default list, or use `[]` to clear it. Use top-level `exclude` to add patterns across all rules.
- Use project-relative paths with forward slashes. `*` matches within a segment and `**` can span folders. For finer control, use top-level `overrides` with a severity, `baseline` with the exact finding message, or `exceptions` with a reason. Each entry requires a rule ID in `rule` and a glob in `path`.

### Read the result

| Exit | Meaning |
| --- | --- |
| `0` | All enabled checks completed without errors. Warnings may still appear. |
| `1` | Checks completed and at least one finding has error severity. |
| `2` | The run failed or a check was incomplete. Inspect stderr and unresolved coverage. Independent findings are retained. |

Text output uses one-based locations. JSON uses project-relative paths and zero-based, end-exclusive UTF-16 ranges. For longer scans, set the overall deadline with `--timeout 5m` or a per-rule deadline with `--rule-timeout 90s`.

## Use language servers as rules

Each language has an independent rule. Install your chosen server on the runner’s `PATH` and enable its rule. For example, this policy asks Pyright to flag undefined Python names in `src` and checks TypeScript in `web`. Merge these entries into the same `rules` mapping as any file limits.

```yaml
schemaVersion: 1
rules:
  lsp-python:
    enabled: true
    severity: error
    options:
      server: pyright-langserver
      minimumSeverity: error
      checks: [reportUndefinedVariable]
      include: ["src/**/*.py"]
  lsp-typescript:
    enabled: true
    severity: warning
    options:
      server: typescript-language-server
      include: ["web/**/*.ts", "web/**/*.tsx"]
```

| Rule | Default server | Other choices |
| --- | --- | --- |
| `lsp-go` | `gopls` | — |
| `lsp-swift` | `sourcekit-lsp` | — |
| `lsp-typescript` | `typescript-language-server` | `vtsls` |
| `lsp-javascript` | `typescript-language-server` | `vtsls` |
| `lsp-python` | `pyright-langserver` | `basedpyright-langserver`, `ruff` |

- `minimumSeverity` filters incoming diagnostics. Choose `error`, `warning` (default), `information`, or `hint`. The rule’s `severity` controls how retained findings affect the exit code.
- `checks` selects exact diagnostic codes. Quote numeric codes such as `"2322"`. An empty list accepts all codes. Server configuration still determines which diagnostics it emits.
- `include` defaults to all paths. The runner opens only matching documents for the rule’s language. It starts one server per owning project root for that rule and scan. A missing server or incomplete report gives exit code 2. A language with no matching files launches no server.
- The [YAML manifest](rules/lsp/rule.yaml) defines the permitted programs, arguments and file extensions. Project settings select a server by name. JavaScript type checking may require `// @ts-check` or `checkJs` in the project configuration.

The runner requests document diagnostics when the server advertises them. For servers that publish updates, it waits for each open file and uses the latest reports after 600 ms without updates. Late diagnostics can arrive after that window. Use these checks in trusted workspaces because language servers may load project plugins and build settings.

## Edit and preview

**Terminal** — In `flowcylint tui`, use ← and → to change rules, ↑ and ↓ to choose a field, and Enter to edit it. Press `g` to switch between global and project settings, `i` to inherit, or `e` to edit the YAML. While editing, Ctrl+U clears the field and Ctrl+J inserts a newline. Press `p` to preview without saving, Esc to return, `s` to save, and `q` to quit.

**RxCode on macOS** — Open the project’s lint settings to edit rules, preview changes and manage the installed release. The app manages its own runner and helper under `~/Library/Application Support/FlowcyLint`.

Right-click a project in the sidebar and open **Project Settings…**. Choose **Global** or **Project**, edit a rule, then choose **Preview** or **Save**. Choose **Lint** in the sidebar context menu to run the saved rules. Select a language under **Language Servers** to choose its server and filters. Use **Edit Source…** for nested options. If another editor changes the file, the save fails and keeps your draft available for comparison.

- Enable **Lint after successful turn** to scan working changes once queued input and repairs finish. The report goes to the originating thread and uses that turn's working directory.
- For eligible Go folders, **Review Split** shows the moves and import edits after an isolated build. **Cancel** leaves the working tree untouched. **Apply** checks for intervening edits and collisions. See [supported splits](docs/layout.md#reviewing-a-split) for current restrictions.

[Project settings](docs/project-lint.png) · [Review a split](docs/review-split.png)

## Rule catalog

| Rule | What it checks |
| --- | --- |
| [`max-file-lines`](rules/max-file-lines/options.schema.json) | Physical lines per text file |
| [`max-folder-files`](docs/layout.md) | Immediate files per folder |
| [`layout`](docs/layout.md) | Allowed trees, required files and JSON keys |
| [`naming`](docs/layout.md#naming) | File and folder conventions for Go, Swift, TypeScript, JavaScript and Python |
| [`swiftui-missing-environment`](docs/swiftui.md) | Required observable models along scene and preview routes |
| [`go-structure`](docs/code.md#go-structure) | Go declarations, complexity, documentation, dependencies and reuse |
| [`boundaries`](docs/code.md#named-boundaries) | Parameter types at named Swift, Python, TypeScript and JavaScript boundaries |
| [`native`](docs/code.md#native-tools) | Diagnostics from golangci-lint, SwiftLint, ESLint and Ruff |

The five [language server rules](#use-language-servers-as-rules) run separately from these eight checks.

**SwiftUI** requires the sibling `flowcylint-swift` helper on macOS. For an Xcode project, select a scheme with `--scheme` or the policy's `scheme` field. The rule defaults to using SourceKit-LSP when needed. Set `options.useLsp` to `false` on this rule to rely on independent local evidence. An ambiguous route remains unresolved. The [SwiftUI guide](docs/swiftui.md) includes a complete policy and a runnable Xcode fixture.

**External tools** must be installed separately. Only run checks that load project plugins, compiler packages or build settings in workspaces you trust. See [code checks](docs/code.md) for provider requirements and limits.

## Development

```sh
make test
make lint
```

`make test` builds the WebAssembly rules and runs the Go tests. `make lint` builds the CLI and checks this tree with the project policy. Some provider fixtures require the tools listed in [the provider script](scripts/check-providers.sh).

Bundled rules live under [rules/](rules/) with a `rule.yaml` manifest and an `options.schema.json` schema for validation and editor controls. Register bundled modules in [catalog.txt](catalog.txt). Third-party plugins can use [the versioned SDK](sdk/v1/) and publish independently. RxCode uses `flowcylint serve --stdio` for [newline-delimited JSON-RPC](internal/protocol/server.go).

See [release automation](docs/release.md) for native archives, signing, local website checks and Cloudflare deployment.
