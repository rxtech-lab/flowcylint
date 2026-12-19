#!/usr/bin/env python3
"""Deterministic definition for ForeignView. Log every request, including notifications."""
import json
from pathlib import Path
import sys

while True:
    line = sys.stdin.buffer.readline()
    if not line:
        break
    count = int(line.partition(b":")[2])
    assert sys.stdin.buffer.readline() == b"\r\n"
    request = json.loads(sys.stdin.buffer.read(count))
    method = request["method"]
    with open("../lsp.log", "a") as log:
        print(method, file=log)
    if method == "initialize":
        result = {"capabilities": {"definitionProvider": True}}
    elif method == "textDocument/definition":
        position = {"line": 1, "character": 14}
        result = [{"uri": Path("Shared/Foreign.swift").resolve().as_uri(),
                   "range": {"start": position, "end": {**position, "character": 25}}}]
    else:
        continue
    reply = json.dumps({"jsonrpc": "2.0", "id": request["id"], "result": result}).encode()
    sys.stdout.buffer.write(f"Content-Length: {len(reply)}\r\n\r\n".encode() + reply)
    sys.stdout.buffer.flush()
