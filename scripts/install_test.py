"""Run after make all on macOS."""
import os
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path

from install import install


class LocalInstallation(unittest.TestCase):
    def test_atomic_pair(self):
        with tempfile.TemporaryDirectory() as work:
            dest = Path(work) / "Application Support/FlowcyLint"
            source = Path(os.getenv("FLOWCYLINT_TEST_BIN", "bin")).resolve()
            first = install(source, dest)
            second = install(source, dest)
            self.assertNotEqual(first, second)
            self.assertEqual((dest / "active").read_text(), second.parent.name)
            for runner in (first, second):
                self.assertTrue(runner.is_file())
                helper = runner.with_name("flowcylint-swift")
                self.assertEqual(subprocess.check_output([helper, "--version"]).strip(), b"1")

            bad = Path(work) / "mismatch"
            bad.mkdir()
            shutil.copy2(first, bad)
            shutil.copy2(first, bad / "flowcylint-swift")
            with self.assertRaises(ValueError):
                install(bad, dest)
            self.assertEqual((dest / "active").read_text(), second.parent.name)
            self.assertEqual(len(list(dest.glob("local-*"))), 2)


if __name__ == "__main__":
    unittest.main()
