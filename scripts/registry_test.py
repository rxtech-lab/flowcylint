"""Build an external WASI rule, install it via CLI/RPC and run it offline."""
import hashlib
import json
import os
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import shutil
import subprocess
import tempfile
import threading
from urllib.parse import parse_qs, urlsplit


def package(root):
    # Build from a separate Go module, just as a third-party author would.
    guest = root / "no-todo"
    shutil.copytree("examples/no-todo", guest)
    (guest / "go.mod").write_text(
        "module example.org/rules\n\ngo 1.26.3\n\n"
        "require github.com/rxtech-lab/flowcylint v0.0.0\n"
        f'replace github.com/rxtech-lab/flowcylint => "{Path.cwd().as_posix()}"\n'
    )
    shutil.copyfile("go.sum", guest / "go.sum")
    subprocess.run(["go", "build", "-mod=mod", "-o", "rule.wasm", "."], cwd=guest,
                   env=dict(os.environ, GOOS="wasip1", GOARCH="wasm", CGO_ENABLED="0"), check=True)
    output = root / "registry"
    subprocess.run(["go", "run", "./cmd/flowcyregistry", "--out", output, "--version", "1.2.3", guest],
                   check=True)
    record, = json.loads((output / "index.json").read_bytes())
    assert record == json.loads((output / "no-todo.json").read_bytes())
    module = (output / "no-todo.wasm").read_bytes()
    assert record["sha256"] == hashlib.sha256(module).hexdigest()
    # A valid WASM header alone has no _start function. Reject it before
    # replacing any files in the existing registry.
    (guest / "rule.wasm").write_bytes(module[:8])
    invalid = subprocess.run(["go", "run", "./cmd/flowcyregistry", "--out", output, guest],
                             capture_output=True, text=True)
    assert invalid.returncode != 0 and "expected WASI command" in invalid.stderr, invalid
    assert (output / "no-todo.wasm").read_bytes() == module
    assert json.loads((output / "index.json").read_bytes()) == [record]
    return record, module


def exercise(root):
    record, module = package(root)
    requests = []

    class Registry(BaseHTTPRequestHandler):
        def do_GET(self):
            requests.append(self.path)
            url = urlsplit(self.path)
            if url.path == "/api/rules":
                args = parse_qs(url.query)
                assert args.get("id") == ["no-todo"] or args.get("q") == ["todo"]
                payload = json.dumps(dict(items=[record], total=1, page=1,
                                          pageSize=int(args["pageSize"][0]))).encode()
            elif url.path == record["downloadUrl"]:
                payload = module
            else:
                self.send_error(404)
                return
            self.send_response(200)
            self.end_headers()
            self.wfile.write(payload)

        def log_message(self, *args):
            pass

    workspace = root / "workspace"
    policy = workspace / ".flowcycode/lint.yaml"
    policy.parent.mkdir(parents=True)
    (workspace / "demo.ts").write_text("// hello\n// TODO\n")
    (workspace / "ignored.ts").write_text("// TODO\n")
    (workspace / ".gitignore").write_text("ignored.ts\n")
    server = ThreadingHTTPServer(("127.0.0.1", 0), Registry)
    base = f"http://127.0.0.1:{server.server_port}"
    env = dict(os.environ, HOME=str(root), XDG_CONFIG_HOME=str(root), FLOWCYLINT_REGISTRY=base)
    runner = Path("bin/flowcylint").resolve()

    def cli(*args):
        return json.loads(subprocess.check_output([runner, *args], cwd=workspace, env=env, timeout=30))

    def rpc(method, **params):
        payload = dict(jsonrpc="2.0", id=1, method="registry/" + method,
                       params=dict(root=str(workspace), **params))
        reply = json.loads(subprocess.check_output([runner, "serve", "--stdio"], env=env,
                                                  input=json.dumps(payload).encode(), timeout=30))
        assert "result" in reply, reply
        return reply["result"]

    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        policy.write_text("schemaVersion: 1\nrules:\n  no-todo:\n    enabled: true\n")
        original = policy.read_bytes()
        report = cli("check", "--json")
        assert [(f["path"], f["rule"], f["range"]["start"]["line"])
                for f in report["findings"]] == [("demo.ts", "no-todo", 1)], report
        assert policy.read_bytes() == original
        assert requests.count("/registry/no-todo.wasm") == 1
        assert cli("registry", "search", "--query", "todo")["items"][0]["installed"]
        rpc("add", name="team", location="registry", url=base)
        cli("registry", "add", "--name", "git", "--location", "release",
            "--repo", "rxtech-lab/flowcylint:v1.0.0")
        assert [s["name"] for s in rpc("sources")] == ["official", "team", "git"]
        rpc("remove", name="git")
        page = rpc("search", query="todo", fetcher="team", page=1, pageSize=2)
        assert page["items"][0]["installed"] is False
        old = policy.read_bytes()
        bad = subprocess.run([runner, "registry", "install", "--fetcher", "team", "--rule", "no-todo",
                              "--sha256", "1" * 64], cwd=workspace, env=env, capture_output=True)
        assert bad.returncode == 2 and policy.read_bytes() == old
        result = rpc("install", fetcher="team", rule="no-todo", sha256=record["sha256"])
        assert result["installed"] and result["id"] == "no-todo"
        assert requests.count("/registry/no-todo.wasm") == 2
        # A new release can publish the same WASM. RxCode should save the
        # current metadata without downloading already verified bytes again.
        record["version"] = "1.2.4"
        page = rpc("search", query="todo", fetcher="team", page=1, pageSize=2)
        assert page["items"][0]["installed"] is True
        result = rpc("install", fetcher="team", rule="no-todo", sha256=record["sha256"])
        assert result["installed"] and result["version"] == "1.2.4"
        assert requests.count("/registry/no-todo.wasm") == 2
    finally:
        server.shutdown()
        server.server_close()
    assert cli("check", "--json") == report
    saved = cli("policy")["document"]["rules"]["no-todo"]
    assert saved["fetcher"] == "team" and saved["sha256"] == record["sha256"]
    assert saved["version"] == "1.2.4" and saved["enabled"] is True


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as directory:
        exercise(Path(directory))
    print("External plugin, registry CLI, RxCode RPC and offline execution passed.")
