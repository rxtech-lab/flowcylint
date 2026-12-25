"""Build an archive once, test its exact bytes, then verify a complete signed release."""
import hashlib
import json
import os
import re
import shutil
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory
from zipfile import ZIP_DEFLATED, ZipFile

TARGETS = (
    "darwin-arm64",
    "linux-amd64",
    "linux-arm64",
    "windows-amd64",
    "windows-arm64",
)


def require(condition, message):
    if not condition:
        raise ValueError(message)


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def run(*args, **kwargs):
    subprocess.run(args, check=True, **kwargs)


def metadata():
    version, commit, catalog = [os.environ[key] for key in ("VERSION", "GITHUB_SHA", "CATALOG")]
    require(re.fullmatch(r"(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)", version),
            "Expected stable release version")
    require(re.fullmatch("[0-9a-f]{40}", commit), "Expected full Git SHA")
    require(re.fullmatch("[0-9a-f]{64}", catalog), "Expected SHA-256 catalog")
    return {"version": version, "commit": commit, "catalog": catalog}


def build(stage, target, meta):
    require(target in TARGETS, "Unknown target")
    platform = subprocess.check_output(["go", "env", "GOOS", "GOARCH"], text=True)
    require("-".join(platform.split()) == target, "Unexpected Go build target")
    head = subprocess.check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    require(head == meta["commit"], "Checkout differs from candidate SHA")
    run("git", "diff", "--exit-code", "--quiet", "HEAD", "--")
    name = "flowcylint.exe" if target.startswith("windows-") else "flowcylint"
    flags = f"-s -w -X main.version={meta['version']} -X main.commit={meta['commit']}"
    run("go", "build", "-mod=readonly", "-trimpath", "-ldflags", flags,
        "-o", stage / name, "./cmd/flowcylint")
    if target.startswith("darwin-"):
        arch = "arm64" if target.endswith("-arm64") else "x86_64"
        swift = ["swift", "build", "--package-path", "helper", "-c", "release", "--arch", arch]
        run(*swift)
        products = Path(subprocess.check_output(swift + ["--show-bin-path"], text=True).strip())
        helper = shutil.copy2(products / "flowcylint-swift", stage)
        run("lipo", helper, "-verify_arch", arch)
    return name


def exercise_scan_progress(binary, project):
    # RxCode uses the stdio server, independently of terminal progress.
    request = {"jsonrpc": "2.0", "id": 1, "method": "scan", "params": {
        "scanId": "smoke", "root": str(project), "projectOnly": True, "progress": True,
    }}
    output = subprocess.check_output([binary, "serve", "--stdio"], cwd=project,
                                     input=(json.dumps(request) + "\n").encode(), timeout=120)
    frames = [json.loads(line) for line in output.splitlines()]
    updates = [m["params"] for m in frames if m.get("method") == "progress"]
    require(updates and all(p["scanId"] == "smoke" for p in updates),
            f"Missing or misrouted scan progress: {frames}")
    require(any(p["rule"] == "max-file-lines" and p["completed"] == 0 for p in updates)
            and updates[-1]["completed"] == updates[-1]["total"] == 1,
            f"Missing active rule or completion: {updates}")
    result = frames[-1].get("result", {})
    require(result.get("scanId") == "smoke" and result.get("filesScanned") == updates[-1]["filesScanned"] > 0,
            f"Missing or inconsistent final file count: {frames}")


def exercise(folder, name, expected):
    binary = folder / name
    actual = json.loads(subprocess.check_output([binary, "version"], cwd=folder))
    require(all(actual.get(k) == v for k, v in expected.items()), f"Wrong runner identity: {actual}")
    project = folder / "Smoke"
    (project / ".flowcycode").mkdir(parents=True)
    policy = project / ".flowcycode/lint.yaml"
    # This file exceeds the default limit. It must only pass if the packaged
    # runner actually loads and applies the project's YAML exclusion.
    (project / "generated.go").write_text("package smoke\n" + "\n" * 400)
    settings = """schemaVersion: 1
exclude: [generated.go]
rules:
  max-file-lines:
    enabled: true
    severity: error
    options: {maxLines: 400}
"""
    policy.write_text(settings)
    for lines in (400, 401):
        (project / "check.go").write_text("package smoke\n" + "\n" * (lines - 2) + "// last")
        check = subprocess.run([binary, "check", "--project-only", "--json"], cwd=project,
                               stdout=subprocess.PIPE, timeout=120, check=False)
        report = json.loads(check.stdout)
        require(check.returncode == lines - 400 == report["exitCode"], str(report))
        require([f["path"] for f in report["findings"]] == ["check.go"] * (lines - 400),
                f"Unexpected findings: {report}")
        for finding in report["findings"]:
            require(finding["rule"] == "max-file-lines" and finding["severity"] == "error"
                    and re.findall(r"\d+", finding["message"]) == ["401", "400"],
                    f"Expected measured count and configured limit: {finding}")
    exercise_scan_progress(binary, project)
    # Use an empty tool search path so hosts with gopls installed still
    # exercise both missing providers and preserve independent findings.
    detached = project.parent / "detached"
    detached.mkdir()
    standalone = shutil.copy2(binary, detached)
    (project / "View.swift").write_text("import SwiftUI\n")
    policy.write_text(settings + """  swiftui-missing-environment:
    enabled: true
    options: {useLsp: false}
  lsp-go:
    enabled: true
    options: {server: gopls}
""")
    check = subprocess.run([standalone, "check", "--project-only", "--json"], cwd=project,
                           env=dict(os.environ, PATH=str(detached)),
                           stdout=subprocess.PIPE, timeout=120, check=False)
    report = json.loads(check.stdout)
    require(check.returncode == report["exitCode"] == 2, str(report))
    require([f["path"] for f in report["findings"]] == ["check.go"], str(report))
    for rule, tool in (("swiftui-missing-environment", "flowcylint-swift"), ("lsp-go", "gopls")):
        require(any(c["rule"] == rule and c["status"] == "unresolved" and tool in c["message"]
                    for c in report["coverage"]), str(report))
    if expected["target"].startswith("darwin-"):
        helper = folder / "flowcylint-swift"
        require(subprocess.check_output([helper, "--version"]).strip() == b"1", "Wrong helper format")
        run(sys.executable, "-B", "scripts/install_test.py",
            env=dict(os.environ, FLOWCYLINT_TEST_BIN=str(folder)))
        run(sys.executable, "rules/swiftui-missing-environment/testdata/check.py", binary)


def package(dist, target, meta):
    dist.mkdir(exist_ok=True)
    require(target in TARGETS, "Unknown target")
    receipt_path = dist / f"{target}.json"
    receipt_path.unlink(missing_ok=True)
    archive = dist / f"flowcylint-{target}.zip"
    expected = dict(meta, target=target, protocol=1, factVersion=1)
    with TemporaryDirectory() as workspace:
        stage = Path(workspace) / "stage"
        stage.mkdir()
        name = build(stage, target, meta)
        with ZipFile(archive, "w", ZIP_DEFLATED) as z:
            z.write(stage / name, name)
            if target.startswith("darwin-"):
                z.write(stage / "flowcylint-swift", "flowcylint-swift")
        checksum = digest(archive)
        outside = Path(workspace) / "installed"
        if target.startswith("darwin-"):
            # Match RxCode's installer so the test also checks executable permissions.
            run("/usr/bin/ditto", "-x", "-k", archive, outside)
        else:
            with ZipFile(archive) as z:
                z.extractall(outside)
                if target.startswith("linux-"):
                    (outside / name).chmod((z.getinfo(name).external_attr >> 16) & 0o777)
        exercise(outside, name, expected)
        require(checksum == digest(archive), "Archive changed during tests")
    receipt = dict(expected, archive=archive.name, sha256=checksum)
    receipt_path.write_text(json.dumps(receipt))


def manifest(dist, meta):
    archives = {f"flowcylint-{target}.zip" for target in TARGETS}
    require({p.name for p in dist.glob("*.zip")} == archives, "Wrong set of archives")
    targets = []
    for target in TARGETS:
        archive = dist / f"flowcylint-{target}.zip"
        receipt = json.loads((dist / f"{target}.json").read_bytes())
        entry = {"target": target, "archive": archive.name, "sha256": digest(archive)}
        require(receipt == dict(meta, **entry, protocol=1, factVersion=1),
                f"Test receipt mismatch for {target}")
        targets.append(entry)
    return (json.dumps(dict(meta, targets=targets), sort_keys=True, indent=2) + "\n").encode()


def sign(dist, meta, private_key):
    data = dist / "manifest.json"
    data.write_bytes(manifest(dist, meta))
    # Pass the secret through stdin without writing the private key to disk.
    run("openssl", "pkeyutl", "-sign", "-rawin", "-inkey", "/dev/stdin",
        "-in", data, "-out", dist / "manifest.sig", input=private_key)


def verify(dist, meta, public_key):
    data = dist / "manifest.json"
    require((dist / "manifest.sig").stat().st_size == 64, "Expected a raw Ed25519 signature")
    run("openssl", "pkeyutl", "-verify", "-rawin", "-pubin", "-inkey", "/dev/stdin",
        "-in", data, "-sigfile", dist / "manifest.sig", input=public_key)
    require(data.read_bytes() == manifest(dist, meta), "Manifest differs from the tested artifacts")


if __name__ == "__main__":
    command, dist, meta = sys.argv[1], Path("dist"), metadata()
    if command == "package":
        package(dist, os.environ["TARGET"], meta)
    elif command == "sign":
        sign(dist, meta, os.environ.pop("FLOWCYLINT_SIGNING_KEY").encode())
    elif command == "verify":
        verify(dist, meta, os.environ["FLOWCYLINT_VERIFY_KEY"].encode())
    else:
        raise SystemExit("Expected package, sign, or verify")
