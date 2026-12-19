"""Install a local, matched macOS pair for RxCode without changing live scans."""
import json
import os
import shutil
import subprocess
import tempfile
from pathlib import Path


def install(source, destination):
    destination.mkdir(parents=True, exist_ok=True)
    stage = Path(tempfile.mkdtemp(dir=destination, prefix="local-"))
    try:
        runner, helper = stage / "flowcylint", stage / "flowcylint-swift"
        for executable in (runner, helper):
            shutil.copy2(source / executable.name, executable)
        info = json.loads(subprocess.check_output([runner, "version"], timeout=15))
        facts = subprocess.check_output([helper, "--version"], timeout=15).strip()
        if (not info["target"].startswith("darwin-") or info["protocol"] != 1
                or info["factVersion"] != 1 or facts != b"1"):
            raise ValueError("Expected a macOS runner and matching version 1 Swift helper")
        # Rename within the same filesystem. Existing processes keep their own siblings.
        pointer = stage / ".pointer"
        pointer.write_text(stage.name)
        os.replace(pointer, destination / "active")
    except Exception:
        shutil.rmtree(stage)
        raise
    return runner


if __name__ == "__main__":
    default = Path.home() / "Library/Application Support/FlowcyLint"
    base = Path(os.getenv("FLOWCYLINT_INSTALL_DIR") or default).resolve()
    print(install(Path("bin").resolve(), base))
