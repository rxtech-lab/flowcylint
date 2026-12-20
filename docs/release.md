# Releasing flowcylint

Pull requests run `make test` and `make lint` on Linux and macOS. The Mac job also builds a local test archive with version `0.0.0`, extracts it using the same `ditto` command as RxCode, tests installing a matched pair, and checks the packaged CLI and stdio server against an isolated Xcode fixture. The fixture uses XcodeGen.

On a push to `main`, the release workflow checks out full history and runs semantic-release in dry-run mode using the root `.releaserc`. A conventional commit that warrants no release skips packaging. A candidate version triggers the same tests and self-lint. The catalog job builds the WASI rules once and distributes their exact bytes to all native builds.

Each of the six jobs builds from the candidate SHA and extracts its zip to a fresh directory. The job checks the binary's version, target, catalog digest, commit and protocol. It then loads a `.flowcycode/lint.yaml` policy, confirms that the runner skips an excluded file and tests the 400/401-line boundary. A second policy also enables SwiftUI inspection and `lsp-go`. With both the Swift helper and `gopls` unavailable, the CLI must identify both missing providers, return exit code `2` and retain the independent line-count error.

Both Macs also verify the helper architecture and version and run the [SwiftUI fixture](swiftui.md). A job emits a receipt containing the tested zip's SHA-256 only after those checks pass. Same-repository macOS pull request checks and Apple Silicon packaging use a self-hosted Mac labeled `macOS`, `ARM64` and `regular`. Fork checks use GitHub-hosted macOS. Intel packaging runs on a GitHub-hosted Intel Mac to test the native binary.

## Signing configuration

Use an Ed25519 key pair dedicated to release signing. Configure the private key in PEM format in the GitHub Actions secret `FLOWCYLINT_SIGNING_KEY` and the public key in PEM format in the repository variable `FLOWCYLINT_VERIFY_KEY`. Never commit a signing key.

RxCode expects the raw 32-byte Ed25519 public key encoded as Base64 in its `FLOWCYLINT_PUBLIC_KEY` build setting. Set the GitHub Actions variable of that name in the RxCode repository. Keep the default public key in RxCode’s `FlowcyLintInstallation.swift` in sync for local builds. Convert the same public PEM used for verification with OpenSSL 3 and check that the decoded value contains 32 bytes.

```sh
openssl pkey -pubin -in public.pem -outform DER | tail -c 32 | openssl base64 -A
```

RxCode requires a trusted public key for downloads. It ignores legacy local builds and keeps the previous release active if verification fails.

The publish job requires the full set of six archives and matching receipts. It signs the exact bytes of `manifest.json` using OpenSSL and verifies `manifest.sig` with the separately configured public key. It recomputes every archive digest, checks that the candidate is still the tip of main, tags that commit as `v<version>`, then publishes the verified files without rebuilding. Only the manifest, its detached 64-byte signature and the six zip archives are published.

To exercise signing and failure cases locally with a disposable key and synthetic receipts, run `python3 -B scripts/release_test.py` with OpenSSL 3 on macOS or Linux. This test never publishes a release.
