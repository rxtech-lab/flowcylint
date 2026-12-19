"""Exercise release gates with fixture receipts and a disposable signing key."""
import json
import subprocess
import tempfile
import unittest
from pathlib import Path

import release


class ReleaseTests(unittest.TestCase):
    def test_manifest(self):
        with tempfile.TemporaryDirectory() as directory:
            dist = Path(directory)
            meta = {"version": "1.10.0", "commit": "1" * 40, "catalog": "2" * 64}
            for target in release.TARGETS:
                archive = dist / f"flowcylint-{target}.zip"
                archive.write_bytes(target.encode())
                receipt = dict(meta, protocol=1, factVersion=1, target=target,
                               archive=archive.name, sha256=release.digest(archive))
                (dist / f"{target}.json").write_text(json.dumps(receipt))
            key = subprocess.check_output(["openssl", "genpkey", "-algorithm", "ED25519"])
            public = subprocess.check_output(["openssl", "pkey", "-pubout"], input=key)
            release.sign(dist, meta, key)
            self.assertEqual((dist / "manifest.sig").stat().st_size, 64)
            release.verify(dist, meta, public)
            with self.assertRaises(ValueError):
                release.verify(dist, dict(meta, version="1.9.0"), public)
            last = dist / f"{target}.json"
            for field, value in (("version", "1.9.0"), ("commit", "3" * 40),
                                 ("catalog", "4" * 64), ("target", "darwin-arm64"),
                                 ("protocol", 2), ("factVersion", 2)):
                with self.subTest(field=field):
                    last.write_text(json.dumps({**receipt, field: value}))
                    with self.assertRaisesRegex(ValueError, "Test receipt mismatch"):
                        release.sign(dist, meta, key)
            last.write_text(json.dumps(receipt))
            signature = dist / "manifest.sig"
            signed = signature.read_bytes()
            signature.write_bytes(bytes([signed[0] ^ 1]) + signed[1:])
            with self.assertRaises(subprocess.CalledProcessError):
                release.verify(dist, meta, public)
            signature.write_bytes(signed)
            archive.write_bytes(b"changed")
            with self.assertRaises(ValueError):
                release.verify(dist, meta, public)
            archive.unlink()
            with self.assertRaises(ValueError):
                release.sign(dist, meta, key)
            (dist / "manifest.json").write_bytes(b"{}")
            with self.assertRaises(subprocess.CalledProcessError):
                release.verify(dist, meta, public)


if __name__ == "__main__":
    unittest.main()
