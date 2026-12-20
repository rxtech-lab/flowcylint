# FlowcyLint plugins

Each rule runs as a WebAssembly command. A registry entry describes the required inputs, option schema, version, module URL and SHA-256 digest. The CLI and RxCode use the same [fetcher interface](../registry/registry.go) for the official registry, custom registries and public GitHub releases.

## Try a rule

Open the [registry](https://lint.flowcy.dev), search for `max-file-lines` and choose **Try rule**. Run lint on the sample, change `maxLines` to `4` and run again. Use the file controls to add or rename project-relative paths. **Options schema** lists allowed values and defaults.

The playground runs the rule in a browser worker. Virtual files stay in memory and disappear when you close the playground. The browser saves sources, the active selection and successful rule options in local storage. **Sources** lets you manage these registry connections independently of your CLI policy.

Rules that depend on local tools, including language servers, show **Use CLI**. Open a rule to copy its install command or download its checksum-verified WASM file.

## Install from a source

Run the CLI from your project directory or pass `--root /path/to/project` after a subcommand. The default scope is `project`. Use `--scope global` for personal settings. CI with `--project-only` needs all referenced sources in the project policy.

```sh
flowcylint registry sources
flowcylint registry search --query swift --page 1 --page-size 10
flowcylint registry install --rule max-file-lines
```

The built-in `official` fetcher uses `https://lint.flowcy.dev`. To add another source, choose a distinct name across both scopes. Replace the example URL or release tag with a source that publishes the [required files](#publish-a-plugin).

```sh
flowcylint registry add --name team --location registry --url https://lint.example.org
flowcylint registry add --name tagged --location release --repo rxtech-lab/flowcylint:v1.0.0
flowcylint registry search --fetcher team --query todo
flowcylint registry install --fetcher team --rule no-todo
flowcylint registry remove --name tagged
```

In RxCode, save outstanding edits, choose **Global** or **Project** in lint settings and open **Rule Registry…**. Select an existing source or choose **Add Source…**, then search for a rule. Review the version, inputs and checksum before choosing **Install Rule**. Installation enables the rule and saves the selected policy immediately. Remove references to a source before deleting it.

### Automatic download and pinning

Here is a project policy for a team that publishes the example plugin. Save it in `.flowcycode/lint.yaml` with your registry URL.

```yaml
schemaVersion: 1
fetchers:
  - name: team
    location: registry
    url: https://lint.example.org
rules:
  no-todo:
    enabled: true
    fetcher: team
    options:
      marker: FIXME
```

When loading a saved policy, the runner reuses bundled rules and cached modules. If a module is missing, it downloads from the named source, defaulting to `official` for a new rule without a source. Automatic download leaves the policy unchanged. The cache lives under `flowcylint/plugins` in the OS user configuration directory.

For reproducible builds, run `registry install` and commit the resulting `fetcher`, `version` and `sha256` fields. Pass `--sha256` with a known digest to verify the choice before saving. A version requires a digest. If the official registry moves on to a new version, the runner can recover an older pin from its tagged GitHub release. For a custom source, keep the pinned bytes available or use a tagged release.

## Build a rule

The [no-todo example](../examples/no-todo/) checks source files for a configurable marker. Build it from this repository's root with Go 1.26.3.

```sh
GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 go build -trimpath \
  -o examples/no-todo/rule.wasm ./examples/no-todo
go run ./cmd/flowcyregistry --version 1.0.0 --out bin/registry ./examples/no-todo
```

To test the full path locally, run `make runner` followed by `python3 -B scripts/registry_test.py`. The test builds the example as a separate Go module, serves it on loopback and checks automatic download, CLI and RxCode RPC installation, digest rejection and offline execution.

To write your own rule, copy the example and update three files.

1. In [rule.yaml](../examples/no-todo/rule.yaml), choose a unique ID and set `interfaceVersion: 1`, `module: rule.wasm` and `optionsSchema: options.schema.json`. Use `warning` or `error` for the default severity. Portable input names are `files`, `dirs`, `roots`, `file.lines` and `file.content`. Request `file.content` for UTF-8 text and use `include` patterns to keep the selected text within 16 MiB.
2. In [options.schema.json](../examples/no-todo/options.schema.json), define a self-contained JSON Schema with `type: object`. The runner merges top-level property defaults with user options before validation.
3. In [main.go](../examples/no-todo/main.go), import `github.com/rxtech-lab/flowcylint/sdk/v1` and call `sdk.Run(check)` with a `func(sdk.Input) sdk.Output`. Return findings with a project-relative path, a message and a zero-based, end-exclusive UTF-16 range. The runner supplies the rule ID and severity. Use coverage status `unresolved` when a check cannot finish.

Other languages can implement the same [v1 JSON contract](../sdk/v1/sdk.go) as a WASI Preview 1 command. Export `_start`, read one input object from stdin and write one output object to stdout. Send logs to stderr. The runner supplies data through stdin and gives the guest no direct filesystem or network access.

## Publish a plugin

The generator writes a single `index.json` array and a pair of files for each rule, `<id>.json` and `<id>.wasm`. Pass multiple plugin directories to generate a single catalog. Choose a distribution method below.

- **GitHub release** — Attach the index as `flowcylint-registry.json` and the corresponding `<id>.wasm` files to the same public tag. The release fetcher uses those filenames regardless of the index's `downloadUrl`. Configure `location: release` and `repo: owner/repository:tag`.
- **Custom registry** — Serve the generated files under `/registry/` and implement the API below. Use an HTTPS base URL without credentials, query or fragment. HTTP works on loopback for local development. Keep module URLs on the same origin as the registry. Enable CORS for the API and modules to support the web playground.

### Registry API

The [Worker](../website/worker.ts) and [search function](../website/lib/registry.ts) provide a reference implementation. Each `GET /api/rules` response contains `items`, `total`, `page` and `pageSize`. Items use the generated record format, including `facts`, `languages`, `schema`, `downloadUrl` and `sha256`. Keep the JSON response within 4 MiB and each module within 32 MiB.

| Request | Result |
| --- | --- |
| `GET /api/rules?q=swift&page=1&pageSize=10` | Case-insensitive substring match on ID, description, title, languages and inputs. The total counts all matches. |
| `GET /api/rules?id=no-todo&page=1&pageSize=1` | Exact ID lookup. Return one matching item or an empty array and a total of zero. |

Pages start at 1. The default page size is 20 and the accepted range is 1–100. Return HTTP 400 for invalid pagination. See [release automation](release.md) to run the reference site locally.
