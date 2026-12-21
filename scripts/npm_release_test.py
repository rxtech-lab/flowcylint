"""Test npm packaging with a real host runner and fixtures for the other targets."""
import base64
import hashlib
import json
import os
import subprocess
import tarfile
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
from zipfile import ZipFile

import npm_release as npm
import release

NATIVE_PACKAGES = ["flowcylint-darwin-arm64", "flowcylint-linux-x64", "flowcylint-linux-arm64"]


def fixtures(dist, runner):
    identity = json.loads(subprocess.check_output([runner, "version"]))
    host = identity["target"]
    meta = {k: identity[k] for k in ("version", "catalog", "commit")}
    for target in release.TARGETS:
        archive = dist / f"flowcylint-{target}.zip"
        with ZipFile(archive, "w") as z:
            if target == host:
                z.write(runner, "flowcylint")
                if target.startswith("darwin-"):
                    z.write(runner.with_name("flowcylint-swift"), "flowcylint-swift")
            elif target.startswith("windows-"):
                z.writestr("flowcylint.exe", target)
            else:
                z.writestr("flowcylint", target)
                if target.startswith("darwin-"):
                    z.writestr("flowcylint-swift", "helper")
        receipt = dict(meta, protocol=1, factVersion=1, target=target,
                       archive=archive.name, sha256=release.digest(archive))
        (dist / f"{target}.json").write_text(json.dumps(receipt))
    (dist / "manifest.json").write_bytes(release.manifest(dist, meta))
    return host, meta


class NpmTests(unittest.TestCase):
    def test_packages(self):
        with tempfile.TemporaryDirectory() as directory:
            dist = Path(directory)
            output = dist / "npm"
            host, meta = fixtures(dist, Path(os.environ.get("FLOWCYLINT_BIN", "bin/flowcylint")))
            npm.pack(dist, output, meta)
            version = meta["version"]
            with tarfile.open(output / f"flowcylint-{version}.tgz") as tgz:
                launcher = json.load(tgz.extractfile("package/package.json"))
                self.assertNotIn("private", launcher)
                self.assertEqual(launcher["version"], version)
                self.assertEqual(launcher["bin"], {"flowcylint": "bin/flowcylint.cjs"})
                self.assertEqual(launcher["optionalDependencies"], dict.fromkeys(NATIVE_PACKAGES, version))
            self.assertEqual({p.name for p in output.glob("*.tgz")},
                             {f"{name}-{version}.tgz" for name in [*NATIVE_PACKAGES, "flowcylint"]})
            for name, pin in launcher["optionalDependencies"].items():
                self.assertEqual(pin, version)
                with tarfile.open(output / f"{name}-{pin}.tgz") as tgz:
                    package = json.load(tgz.extractfile("package/package.json"))
                    _, system, arch = name.split("-")
                    self.assertEqual(package["os"], [system])
                    self.assertEqual(package["cpu"], [arch])
                    self.assertTrue(tgz.getmember("package/bin/flowcylint").mode & 0o111)
                    if system == "darwin":
                        self.assertTrue(tgz.getmember("package/bin/flowcylint-swift").mode & 0o111)
            npm.smoke_test(output, meta, host)
            (dist / f"flowcylint-{host}.zip").write_bytes(b"changed")
            with self.assertRaisesRegex(ValueError, "receipt mismatch"):
                npm.pack(dist, output, meta)

    def test_publish_and_retry(self):
        with tempfile.TemporaryDirectory() as directory:
            output = Path(directory)
            names = [*NATIVE_PACKAGES, "flowcylint"]
            for name in names:
                (output / f"{name}-1.0.0.tgz").write_bytes(b"")
            integrity = "sha512-" + base64.b64encode(hashlib.sha512(b"").digest()).decode()
            with patch.object(npm, "lookup", side_effect=[None, None, integrity] * len(names)), \
                    patch.object(npm.time, "sleep") as sleep, \
                    patch.object(npm, "run") as run:
                npm.publish(output, "1.0.0")
                self.assertEqual(sleep.call_count, len(names))
                self.assertEqual([call.args[2].name for call in run.call_args_list],
                                 [f"{name}-1.0.0.tgz" for name in names])
            with patch.object(npm, "lookup", return_value=integrity), patch.object(npm, "run") as run:
                npm.publish(output, "1.0.0")
                run.assert_not_called()
                (output / f"{names[0]}-1.0.0.tgz").write_bytes(b"changed")
                with self.assertRaisesRegex(ValueError, "mismatched"):
                    npm.publish(output, "1.0.0")
                run.assert_not_called()


if __name__ == "__main__":
    unittest.main()
