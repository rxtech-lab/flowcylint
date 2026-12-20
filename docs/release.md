# Releasing flowcylint

Pull requests run `make test` and `make lint` on Linux and macOS. The Mac job also builds a local test archive with version `0.0.0`, extracts it using the same `ditto` command as RxCode, tests installing a matched pair, and checks the packaged CLI and stdio server against an isolated Xcode fixture. The fixture uses XcodeGen.

Releases are triggered manually from `main` by dispatching the [Create a new release workflow](../.github/workflows/create-release.yaml), which invokes the reusable [release workflow](../.github/workflows/release.yaml). It checks out full history and runs semantic-release in dry-run mode using the root `.releaserc`. When no conventional commit warrants a release, packaging and publishing are skipped. A candidate version triggers the same tests and self-lint. The candidate job builds the WASI rules once and distributes their exact bytes to all native builds and the website job.

Each of the six jobs builds from the candidate SHA and extracts its zip to a fresh directory. The job checks the binary's version, target, catalog digest, commit and protocol. It then loads a `.flowcycode/lint.yaml` policy, confirms that the runner skips an excluded file and tests the 400/401-line boundary. A second policy also enables SwiftUI inspection and `lsp-go`. With both the Swift helper and `gopls` unavailable, the CLI must identify both missing providers, return exit code `2` and retain the independent line-count error.

Both Macs also verify the helper architecture and version and run the [SwiftUI fixture](swiftui.md). A job emits a receipt containing the tested zip's SHA-256 only after those checks pass. Same-repository macOS pull request checks and Apple Silicon packaging use a self-hosted Mac labeled `macOS`, `ARM64` and `regular`. Fork checks use GitHub-hosted macOS. Intel packaging runs on a GitHub-hosted Intel Mac to test the native binary.

## Signing configuration

Use an Ed25519 key pair dedicated to release signing. Configure the private key in PEM format in the GitHub Actions secret `FLOWCYLINT_SIGNING_KEY` and the public key in PEM format in the repository variable `FLOWCYLINT_VERIFY_KEY`. Never commit a signing key.

RxCode expects the raw 32-byte Ed25519 public key encoded as Base64 in its `FLOWCYLINT_PUBLIC_KEY` build setting. Set the GitHub Actions variable of that name in the RxCode repository. Keep the default public key in RxCode’s `FlowcyLintInstallation.swift` in sync for local builds. Convert the same public PEM used for verification with OpenSSL 3 and check that the decoded value contains 32 bytes.

```sh
openssl pkey -pubin -in public.pem -outform DER | tail -c 32 | openssl base64 -A
```

RxCode requires a trusted public key for downloads. It ignores legacy local builds and keeps the previous release active if verification fails.

The publish job requires the full set of six archives and matching receipts. It signs the exact bytes of `manifest.json` using OpenSSL and verifies `manifest.sig` with the separately configured public key. It recomputes every archive digest, checks that the candidate is still the tip of main, tags that commit as `v<version>`, then publishes the verified files without rebuilding. The signed manifest covers the six native zip archives. The registry index and WASM modules are separate assets with their own checksum checks.

To exercise signing and failure cases locally with a disposable key and synthetic receipts, run `python3 -B scripts/release_test.py` with OpenSSL 3 on macOS or Linux. This test never publishes a release.

## Registry and Cloudflare

The website job generates the [registry](plugins.md#registry-api) with the candidate version, including each rule's input facts and options schema. It builds the Next.js static export, runs a Wrangler dry run and uploads `website/out/`. Before publishing, the workflow checks the version and module SHA-256 values in the generated index. GitHub receives `flowcylint-registry.json` and one `<id>.wasm` per entry, including each language-specific LSP rule.

Configure the GitHub Actions secrets `CLOUDFLARE_ACCOUNT_ID` and `CLOUDFLARE_API_TOKEN` for the account that manages `lint.flowcy.dev`. The token needs permission to deploy the `flowcylint-registry` Pages project, the Worker and its custom domain in [wrangler.jsonc](../website/wrangler.jsonc). After GitHub publishes the release, the deploy job downloads the same static export and runs `npm run deploy` from `website/`. The Pages Functions API at `flowcylint-registry.pages.dev` shares its implementation with the Worker at `lint.flowcy.dev`. If only deployment fails, retry the failed job to reuse the published build.

If either Cloudflare secret is missing, the workflow warns and skips deployment. To deploy that release from a clean checkout of its tag with Wrangler authenticated, run the following from the repository root, setting `RUN_ID` to the release workflow run ID.

```sh
gh run download "$RUN_ID" -n registry-site -D website/out
cd website
npm ci
npm run deploy
```

Keep rule source, manifests and schemas in Git. The build generates the WASM modules and registry files. The publish job downloads the GitHub release index and modules again and checks their bytes against the tested export.

### Local checks

Use Go 1.26.3 and Node.js 24 from the repository root. The Linux pull request job also exercises the registry CLI, a third-party plugin and the browser playground.

```sh
make registry
cd website
npm ci
npm run check
npm run build
npx wrangler pages functions build --outdir .wrangler/pages
npx wrangler deploy --dry-run
npx playwright install chromium
npm run test:browser
```

For live editing, run `npm run dev` in `website/` after generating the registry and installing dependencies. The development server serves the website and API at `http://127.0.0.1:3000`. From the repository root, run `FLOWCYLINT_REGISTRY=http://127.0.0.1:3000 bin/flowcylint registry search --query naming` after `make runner` to test the local catalog.

## Homebrew tap

After GitHub publishes a release, the `homebrew` job downloads `manifest.json` from `v<version>`, renders `Formula/flowcylint.rb` with `scripts/homebrew.py`, and opens a pull request (with auto-merge enabled when supported) against `rxtech-lab/homebrew-tap` (or the repository configured in the `HOMEBREW_TAP_REPO` variable).

Configure the GitHub Actions secret `HOMEBREW_TAP_TOKEN` with a fine-grained Personal Access Token (or GitHub App token) granted `Contents: Read and write` and `Pull requests: Read and write` on the tap repository. If `HOMEBREW_TAP_TOKEN` is unset, the workflow warns and skips the tap update.

To regenerate the formula manually for an existing release tag:

```sh
gh release download "v$VERSION" --pattern manifest.json --dir .
python3 -B scripts/homebrew.py --manifest manifest.json --output /path/to/homebrew-tap/Formula/flowcylint.rb
```
