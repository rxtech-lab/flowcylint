"""Render the Homebrew formula for flowcylint from a verified release manifest."""
import argparse
import json
import re
import sys
from pathlib import Path

DEFAULT_REPO = "rxtech-lab/flowcylint"
VERSION_RE = re.compile(r"^(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$")
SHA256_RE = re.compile(r"^[0-9a-f]{64}$")
REPO_RE = re.compile(r"^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$")


def require(condition, message):
    if not condition:
        raise ValueError(message)


def parse_targets(manifest):
    version = manifest.get("version")
    require(isinstance(version, str) and VERSION_RE.fullmatch(version),
            f"Expected stable release version, got {version!r}")
    entries = manifest.get("targets")
    require(isinstance(entries, list) and entries, "Manifest targets must be a non-empty list")
    by_target = {}
    for entry in entries:
        require(isinstance(entry, dict), "Manifest target entry must be an object")
        target = entry.get("target")
        archive = entry.get("archive")
        sha256 = entry.get("sha256")
        require(isinstance(target, str) and target, f"Invalid target: {target!r}")
        require(target not in by_target, f"Duplicate target in manifest: {target}")
        require(isinstance(archive, str) and archive == f"flowcylint-{target}.zip",
                f"Unexpected archive name for {target}: {archive!r}")
        require(isinstance(sha256, str) and SHA256_RE.fullmatch(sha256),
                f"Invalid SHA-256 for {target}: {sha256!r}")
        by_target[target] = {"archive": archive, "sha256": sha256}
    require("darwin-arm64" in by_target, "Manifest must include darwin-arm64")
    return version, by_target


def render_os_block(os_keyword, repo, arm_entry, intel_entry):
    if not arm_entry and not intel_entry:
        return []
    lines = [f"  {os_keyword} do"]
    for arch_keyword, entry in (("on_arm", arm_entry), ("on_intel", intel_entry)):
        if not entry:
            continue
        lines.extend([
            f"    {arch_keyword} do",
            f'      url "https://github.com/{repo}/releases/download/v#{{version}}/{entry["archive"]}"',
            f'      sha256 "{entry["sha256"]}"',
            "    end",
        ])
    lines.append("  end")
    return lines


def render_formula(manifest, repo=DEFAULT_REPO):
    require(isinstance(repo, str) and REPO_RE.fullmatch(repo), f"Invalid GitHub repository: {repo!r}")
    version, targets = parse_targets(manifest)
    macos_block = render_os_block(
        "on_macos",
        repo,
        targets.get("darwin-arm64"),
        targets.get("darwin-amd64"),
    )
    linux_block = render_os_block(
        "on_linux",
        repo,
        targets.get("linux-arm64"),
        targets.get("linux-amd64"),
    )
    lines = [
        "class Flowcylint < Formula",
        '  desc "Linter CLI and WASI rule runner for Flowcy"',
        f'  homepage "https://github.com/{repo}"',
        f'  version "{version}"',
        "",
        *macos_block,
    ]
    if linux_block:
        lines.append("")
        lines.extend(linux_block)
    lines.extend([
        "",
        "  def install",
        '    bin.install "flowcylint"',
        '    bin.install "flowcylint-swift" if OS.mac?',
        "  end",
        "",
        "  test do",
        '    output = shell_output("#{bin}/flowcylint version")',
        "    assert_match version.to_s, output",
        "  end",
        "end",
        "",
    ])
    return "\n".join(lines)


def main(argv=None):
    parser = argparse.ArgumentParser(description="Generate Formula/flowcylint.rb from manifest.json")
    parser.add_argument("--manifest", required=True, type=Path, help="Path to release manifest.json")
    parser.add_argument("--output", type=Path, help="Output path for the Ruby formula")
    parser.add_argument("--repo", default=DEFAULT_REPO, help="GitHub owner/repo for release downloads")
    args = parser.parse_args(argv)
    manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
    formula = render_formula(manifest, repo=args.repo)
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(formula, encoding="utf-8")
    else:
        sys.stdout.write(formula)


if __name__ == "__main__":
    main()
