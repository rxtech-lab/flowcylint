"""Pack the verified native release for npm and publish the launcher last."""
import base64
import hashlib
import json
import shutil
import subprocess
import sys
import time
from pathlib import Path
from tempfile import TemporaryDirectory
from urllib.error import HTTPError
from urllib.request import urlopen
from zipfile import ZipFile

from release import TARGETS, manifest, metadata, require, run

REGISTRY = "https://registry.npmjs.org"
TEMPLATE = Path("npm/cli")


def platform_for(target):
    system, arch = target.split("-")
    return ("win32" if system == "windows" else system, "x64" if arch == "amd64" else arch)


def native_name(target):
    system, arch = platform_for(target)
    return f"flowcylint-{system}-{arch}"


def pack(dist, output, meta):
    require((dist / "manifest.json").read_bytes() == manifest(dist, meta),
            "Release files differ from the verified manifest")
    version = meta["version"]
    launcher = json.loads((TEMPLATE / "package.json").read_text())
    del launcher["private"]
    launcher["version"] = version
    launcher["optionalDependencies"] = {native_name(t): version for t in TARGETS}
    output.mkdir(parents=True, exist_ok=True)

    with TemporaryDirectory() as directory:
        stage = Path(directory)

        def archive(package):
            folder = stage / package["name"]
            (folder / "package.json").write_text(json.dumps(package, indent=2) + "\n")
            run("npm", "pack", "--ignore-scripts", "--silent", "--pack-destination", output, folder)

        for target in TARGETS:
            system, arch = platform_for(target)
            name = native_name(target)
            folder = stage / name / "bin"
            folder.mkdir(parents=True)
            files = ["flowcylint.exe" if system == "win32" else "flowcylint"]
            if system == "darwin":
                files.append("flowcylint-swift")
            with ZipFile(dist / f"flowcylint-{target}.zip") as source:
                for filename in files:
                    binary = folder / filename
                    binary.write_bytes(source.read(filename))
                    binary.chmod(0o755)
            package = {key: launcher[key] for key in
                       ("version", "license", "repository", "files", "publishConfig")}
            archive(dict(package, name=name, os=[system], cpu=[arch],
                         description=f"Native executable for flowcylint on {system}/{arch}"))

        shutil.copytree(TEMPLATE / "bin", stage / "flowcylint/bin")
        shutil.copyfile("README.md", stage / "flowcylint/README.md")
        archive(launcher)


def smoke_test(output, meta, target="linux-amd64"):
    """Exercise the packed CLI offline before tagging a release."""
    version = meta["version"]
    with TemporaryDirectory() as directory:
        project = Path(directory)
        (project / "package.json").write_text('{"private":true}')
        run("npm", "install", "--ignore-scripts", "--offline", "--no-audit", "--no-fund",
            output.resolve() / f"{native_name(target)}-{version}.tgz",
            output.resolve() / f"flowcylint-{version}.tgz", cwd=project)
        cli = project / "node_modules/.bin/flowcylint"
        actual = json.loads(subprocess.check_output([cli, "version"], cwd=project))
        require(all(actual.get(k) == v for k, v in dict(meta, target=target).items()), f"Wrong npm CLI: {actual}")
        if target.startswith("darwin-"):
            helper = project / "node_modules" / native_name(target) / "bin/flowcylint-swift"
            require(subprocess.check_output([helper, "--version"]).strip() == b"1", "Wrong Swift helper")
        (project / "too-long.go").write_text("package test\n" * 401)
        check = subprocess.run([cli, "check", "--project-only", "--json"], cwd=project,
                               stdout=subprocess.PIPE, timeout=120, check=False)
        require(check.returncode == 1 and json.loads(check.stdout)["exitCode"] == 1,
                "npm launcher did not preserve the lint failure")


def lookup(name, version):
    try:
        with urlopen(f"{REGISTRY}/{name}/{version}", timeout=20) as response:
            return json.load(response)["dist"]["integrity"]
    except HTTPError as error:
        if error.code == 404:
            return None
        raise


def publish(output, version):
    # A failed job can resume only when published tarballs match byte for byte.
    for name in [*(native_name(t) for t in TARGETS), "flowcylint"]:
        archive = output.resolve() / f"{name}-{version}.tgz"
        digest = hashlib.sha512(archive.read_bytes()).digest()
        expected = "sha512-" + base64.b64encode(digest).decode()
        integrity = lookup(name, version)
        if integrity is None:
            run("npm", "publish", archive, "--registry", REGISTRY, "--access", "public",
                "--ignore-scripts")
            # npm may accept a publish and serve only a staging placeholder
            # for several minutes before the requested version is available.
            deadline = time.monotonic() + 15 * 60
            while time.monotonic() < deadline:
                integrity = lookup(name, version)
                if integrity is not None:
                    break
                time.sleep(5)
        require(integrity == expected, f"Missing or mismatched npm tarball for {name}@{version}")
        print(f"Verified {name}@{version}", flush=True)


if __name__ == "__main__":
    command, meta = sys.argv[1], metadata()
    output = Path("dist/npm")
    if command == "pack":
        pack(Path("dist"), output, meta)
        smoke_test(output, meta)
    elif command == "publish":
        publish(output, meta["version"])
    else:
        raise SystemExit("Expected pack or publish")
