"""Run the archive pair outside the checkout against an independently built Xcode app."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile

FIXTURES = Path(__file__).resolve().parent
RULE = "swiftui-missing-environment"
ROUTE = ["Settings", "SettingsRoot", "SettingsView"]


def policy(lsp):
    return {"schemaVersion": 1, "rules": {
        RULE: {"enabled": True, "options": {"useLsp": lsp}},
        "max-file-lines": {"enabled": False}
    }}


def verify(report, code, missing, preview=True):
    assert report["exitCode"] == code, report
    assert len(report["findings"]) == int(missing), report
    if missing:
        error = report["findings"][0]
        assert error["route"] == ROUTE and error["path"] == "Mac/View.swift", error
        line = '        Text("🪟 " + '
        start = len(line.encode("utf-16-le")) // 2
        assert error["range"] == {
            "start": {"line": 4, "character": start},
            "end": {"line": 4, "character": start + len("navigation")}
        }, error
    if preview:
        assert any(c["status"] == "verified" and c["route"][0] == "#Preview"
                   and "Supplied" in c["message"] for c in report["coverage"]), report
    if code == 2:
        assert any(c["status"] == "unresolved" for c in report["coverage"]), report
    return report


def run(work, original):
    binary = work / "flowcylint"
    shutil.copy2(original, binary)
    root = work / "Project"
    for folder in ["Mac", "Shared", ".flowcycode"]:
        (root / folder).mkdir(parents=True)
    shutil.copy2(FIXTURES / "project.yml", root)
    foreign = root / "Shared/Foreign.swift"
    foreign.write_text("""import SwiftUI
public struct ForeignView: View {
    public init() {}
    public var body: some View { ForeignChild().environment(SharedModel()) }
}
@Observable final class SharedModel {
    var title = "shared"
}
struct ForeignChild: View {
    @Environment(SharedModel.self) var model
    var body: some View { Text(model.title) }
}
""")
    app = root / "Mac/App.swift"
    view = root / "Mac/View.swift"
    ancestor, child = (FIXTURES / "Settings.swift").read_text().split("struct SettingsView:")
    ancestor = "import Shared\n" + ancestor
    child = "import SwiftUI\nstruct SettingsView:" + child
    app.write_text(ancestor)
    view.write_text(child)
    subprocess.run(["xcodegen", "generate"], cwd=root, check=True)
    subprocess.run(["xcodebuild", "-quiet", "-project", "Fixture.xcodeproj", "-scheme", "Fixture",
                    "-derivedDataPath", str(work / "Build"), "-destination", "platform=macOS",
                    "CODE_SIGNING_ALLOWED=NO", "build"], cwd=root, check=True)
    config = root / ".flowcycode/lint.json"
    config.write_text(json.dumps(policy(False)))

    def cli(code, missing, preview=True, scheme="Fixture"):
        result = subprocess.run([binary, "check", "--root", root, "--scheme", scheme,
                                 "--project-only", "--json"], cwd=work, stdout=subprocess.PIPE,
                                text=True, timeout=120)
        assert result.returncode == code, result
        return verify(json.loads(result.stdout), code, missing, preview)

    no_helper = cli(2, False, False)
    assert "flowcylint-swift" in str(no_helper)
    shutil.copy2(original.with_name("flowcylint-swift"), work)
    cli(1, True)
    # Keep the first scan on a legacy JSON project. All remaining scans
    # use the preferred YAML policy with the same per-rule opt-out.
    config.rename(config.with_suffix(".yaml"))
    config.with_suffix(".yaml").write_text("""schemaVersion: 1
rules:
  swiftui-missing-environment:
    enabled: true
    options:
      useLsp: false
  max-file-lines:
    enabled: false
""")
    cli(1, True, scheme="")
    installed = ancestor.replace("SettingsRoot()", "SettingsRoot().environment(navigation)")
    app.write_text(installed)
    cli(0, False)
    app.write_text(ancestor.replace("SettingsView()", "SettingsView().environment(SettingsNavigation())"))
    cli(0, False)
    # A builder invoked through self still carries the scene context. Data
    # arguments and values constructed in action callbacks are not view routes.
    builder = ancestor.replace("        content\n", "        self.content()\n").replace(
        "private var content: some View", "private func content() -> some View").replace(
        "SettingsView()", "SettingsView().frame(width: CGFloat(180)).task { _ = Date() }")
    app.write_text(builder)
    cli(1, True)
    # The first trailing closure can be an action or a label. Check both
    # forms, including buttons with a second, labeled trailing closure.
    actions = """Button("Create") { _ = SettingsView() }
        Button { _ = SettingsView() } label: { Text("Create") }"""
    app.write_text(ancestor.replace("SettingsView()", actions))
    cli(0, False)
    for label in ["Button(action: {}) { SettingsView() }", "Button {} label: { SettingsView() }"]:
        app.write_text(ancestor.replace("SettingsView()", label))
        cli(1, True)
    # A nearer supplier inside an unknown modifier still wins. Moving the
    # same supplier outside it leaves the contents uncertain instead.
    modifier = "\nextension View { func opaqueTheme() -> some View { self } }\n"
    app.write_text(installed.replace(".environment(navigation)", ".environment(navigation).opaqueTheme()") + modifier)
    cli(0, False)
    app.write_text(installed.replace(".environment(navigation)", ".opaqueTheme().environment(navigation)") + modifier)
    cli(2, False)
    app.write_text(ancestor)
    conditional = child.replace('        Text("🪟 ', '        if Bool.random() { Text("🪟 ').replace(
        "navigation.request)\n", "navigation.request) }\n")
    view.write_text(conditional)
    assert "Conditional environment read" in str(cli(2, False))
    child_only = child.replace("navigation.request)", "navigation.request).environment(SettingsNavigation())")
    view.write_text(child_only)
    cli(1, True)
    view.write_text(child)
    opaque = ancestor.replace("SettingsRoot()", "SettingsRoot()\n            opaque { SettingsRoot() }")
    opaque += "\nfunc opaque<V: View>(@ViewBuilder content: () -> V) -> some View { content() }\n"
    app.write_text(opaque)
    cli(2, True)
    app.write_text(ancestor)

    lsp = work / "sourcekit-lsp"
    shutil.copy2(FIXTURES / "fixture_lsp.py", lsp)
    lsp.chmod(0o755)
    log = work / "lsp.log"
    env = dict(os.environ, PATH=str(work) + os.pathsep + os.environ["PATH"])
    with subprocess.Popen([binary, "serve", "--stdio"], cwd=work, env=env, text=True,
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE) as server:
        seq = 0

        def scan(lsp, code, missing, paths=None):
            nonlocal seq
            seq += 1
            params = {"root": str(root), "scheme": "Fixture", "scanId": str(seq),
                      "projectOnly": True, "draft": policy(lsp), "paths": paths or []}
            request = {"jsonrpc": "2.0", "id": seq, "method": "scan", "params": params}
            print(json.dumps(request), file=server.stdin, flush=True)
            while True:
                response = json.loads(server.stdout.readline())
                if "method" in response:
                    assert response["params"]["scanId"] == str(seq)
                    continue
                assert response["id"] == seq and "result" in response, response
                return verify(response["result"], code, missing)

        try:
            scan(False, 1, True)
            app.write_text(installed)
            partial = scan(False, 0, False, ["Mac/App.swift"])
            full = scan(False, 0, False)
            assert partial["coverage"] == full["coverage"]
            app.write_text(ancestor)
            view.write_text(child_only)
            scan(True, 1, True)
            view.write_text(child)
            app.write_text(opaque)
            scan(True, 2, True)
            app.write_text(ancestor.replace("SettingsRoot()", "SettingsRoot()\n            ForeignView()"))
            scan(False, 2, True)
            assert not log.exists()
            enabled = scan(True, 1, True)
            assert any(c["status"] == "verified" and c["route"] == ["Settings", "ForeignView", "ForeignChild"]
                       and "sourcekit-lsp" in c["message"] for c in enabled["coverage"]), enabled
            requests = log.read_text()
            assert "textDocument/definition" in requests
            disabled = scan(False, 2, True)
            assert log.read_text() == requests and "sourcekit-lsp" not in str(disabled)
            assert any("ForeignView" in c["message"] for c in disabled["coverage"])
        finally:
            server.stdin.close()
    print("Xcode, CLI, stdio, ancestor edit, model scope and cold/warm LSP opt-out passed")


if __name__ == "__main__":
    with tempfile.TemporaryDirectory(prefix="flowcy-fixture-") as scratch:
        run(Path(scratch).resolve(), Path(sys.argv[1]).resolve())
