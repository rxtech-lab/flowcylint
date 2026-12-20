# flowcylint

Run the same project checks from the command line, the terminal editor, CI, and RxCode.

## How to install

### Homebrew (macOS and Linux)

```sh
brew install rxtech-lab/tap/flowcylint
flowcylint version
```

### GitHub Releases

Download the zip for your OS and architecture from [GitHub Releases](https://github.com/rxtech-lab/flowcylint/releases/latest) and extract it to a directory on your `PATH`. On macOS, keep `flowcylint-swift` beside `flowcylint`.

### RxCode (macOS)

Open a project's lint settings in RxCode and choose **Download from GitHub** (or **Update to Latest**).

## How to run lint

Run checks in the current directory or target another workspace:

```sh
flowcylint check
flowcylint check --root /path/to/your/project
flowcylint check --project-only
flowcylint check --changed
flowcylint tui --root /path/to/your/project
```

By default, `max-file-lines` runs (400 lines max). Use `--project-only` in CI to ignore personal settings, and `--json` for machine-readable output.

## How to install lint rules

Browse the [rule registry](https://lint.flowcy.dev) or install rules directly into your project's `.flowcycode/lint.yaml` policy:

```sh
flowcylint registry search --query naming
flowcylint registry install --rule naming
flowcylint check
```

Bundled rules work offline; pinned registry plugins are fetched and cached automatically when needed.

## How to compile locally

Requires **Go 1.26.3** and **Make** (plus **Swift 6.2+** on macOS to build `flowcylint-swift`):

```sh
make all        # builds bin/flowcylint (and bin/flowcylint-swift on macOS)
make runner     # builds bin/flowcylint only
make test       # builds WASI rules and runs Go tests
make lint       # lints this repository with .flowcycode/lint.yaml
```

## Documentation

More details live in [`docs/`](docs/):

- [Configuration, language servers, TUI, and rule catalog](docs/usage.md)
- [Plugin guide, registry API, and SDK](docs/plugins.md)
- [Layout, folder limits, and naming rules](docs/layout.md)
- [Go structure, boundaries, and native tool checks](docs/code.md)
- [SwiftUI environment checks](docs/swiftui.md)
- [Release automation, signing, Cloudflare, and Homebrew tap](docs/release.md)
