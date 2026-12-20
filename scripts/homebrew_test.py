"""Tests for Homebrew formula generation from release manifests."""
import json
import tempfile
import unittest
from pathlib import Path

import homebrew


def make_manifest(targets, version="1.3.1"):
    return {
        "version": version,
        "commit": "1" * 40,
        "catalog": "2" * 64,
        "targets": [
            {
                "target": target,
                "archive": f"flowcylint-{target}.zip",
                "sha256": f"{index:064x}",
            }
            for index, target in enumerate(targets, start=1)
        ],
    }


class HomebrewTests(unittest.TestCase):
    def test_render_all_unix_targets(self):
        manifest = make_manifest([
            "darwin-arm64",
            "darwin-amd64",
            "linux-arm64",
            "linux-amd64",
            "windows-arm64",
            "windows-amd64",
        ])
        formula = homebrew.render_formula(manifest)
        self.assertIn('version "1.3.1"', formula)
        self.assertIn("flowcylint-darwin-arm64.zip", formula)
        self.assertIn("flowcylint-darwin-amd64.zip", formula)
        self.assertIn("flowcylint-linux-arm64.zip", formula)
        self.assertIn("flowcylint-linux-amd64.zip", formula)
        self.assertNotIn("windows", formula)
        self.assertIn('bin.install "flowcylint"', formula)
        self.assertIn('bin.install "flowcylint-swift" if OS.mac?', formula)

    def test_render_without_intel_mac(self):
        manifest = make_manifest([
            "darwin-arm64",
            "linux-arm64",
            "linux-amd64",
            "windows-arm64",
            "windows-amd64",
        ])
        formula = homebrew.render_formula(manifest)
        self.assertIn("flowcylint-darwin-arm64.zip", formula)
        self.assertNotIn("darwin-amd64", formula)
        self.assertIn("flowcylint-linux-arm64.zip", formula)
        self.assertIn("flowcylint-linux-amd64.zip", formula)

    def test_rejects_invalid_manifest(self):
        with self.assertRaises(ValueError):
            homebrew.render_formula(make_manifest(["linux-amd64"]))
        with self.assertRaises(ValueError):
            homebrew.render_formula(make_manifest(["darwin-arm64"], version="v1.3.1"))
        bad_sha = make_manifest(["darwin-arm64"])
        bad_sha["targets"][0]["sha256"] = "not-a-sha"
        with self.assertRaises(ValueError):
            homebrew.render_formula(bad_sha)

    def test_cli_writes_output_file(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            manifest_path = root / "manifest.json"
            output_path = root / "Formula" / "flowcylint.rb"
            manifest_path.write_text(json.dumps(make_manifest(["darwin-arm64", "linux-amd64"])))
            homebrew.main(["--manifest", str(manifest_path), "--output", str(output_path)])
            self.assertTrue(output_path.exists())
            self.assertIn("class Flowcylint < Formula", output_path.read_text())


if __name__ == "__main__":
    unittest.main()
