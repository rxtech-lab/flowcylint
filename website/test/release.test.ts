import { strict as assert } from "node:assert";
import { test } from "node:test";
import { api } from "../worker";

const release = "https://github.com/org/rules/releases/download/v1.0.0/";
const asset = "https://release-assets.githubusercontent.com/asset?token=abc";

async function request(id = "", query: Record<string, string> = {}) {
  const url = new URL("https://lint.flowcy.dev/api/releases?repo=org/rules:v1.0.0");
  if (id) url.searchParams.set("id", id);
  for (const [key, value] of Object.entries(query)) url.searchParams.set(key, value);
  const response = await api(new Request(url, { headers: { Authorization: "private" } }), async () => []);
  assert.equal(response.headers.get("access-control-allow-origin"), "*");
  return response;
}

test("relay a chunked GitHub index, following one trusted redirect without client headers", async t => {
  const calls: string[] = [];
  t.mock.method(globalThis, "fetch", async (url: URL | string, init: RequestInit) => {
    calls.push(String(url));
    assert.equal(init.redirect, "manual");
    assert.equal(new Headers(init.headers).has("authorization"), false);
    if (calls.length === 1) return Response.redirect(asset, 302);
    return new Response(new ReadableStream({
      start(controller) {
        controller.enqueue(new Uint8Array([91]));
        controller.enqueue(new Uint8Array([93]));
        controller.close();
      },
    }));
  });
  const response = await request();
  assert.equal(response.status, 200);
  assert.deepEqual(calls, [release + "flowcylint-registry.json", asset]);
  assert.equal(response.headers.get("content-type"), "application/json");
  assert.deepEqual(await response.json(), []);
});

test("filter a pinned release before paginating while preserving its full playground index", async t => {
  const index = ["swift", "go", "swift"].map((language, n) => ({
    id: "rule-" + n, interfaceVersion: 1, version: "1", description: "Check names",
    defaultEnabled: true, defaultSeverity: "error", languages: [language], facts: ["roots"],
    schema: { type: "object" }, sha256: "a".repeat(64), downloadUrl: "rule-" + n + ".wasm",
  }));
  t.mock.method(globalThis, "fetch", async (url: string) => {
    assert.equal(url, release + "flowcylint-registry.json");
    return Response.json(index);
  });
  const query = { q: "SWIFT", page: "2", pageSize: "1" };
  const response = await request("", query);
  assert.equal(response.status, 200);
  assert.deepEqual(await response.json(), { total: 2, page: 2, pageSize: 1, items: [index[2]] });
  assert.deepEqual(await (await request()).json(), index);
  assert.equal((await request("", { pageSize: "101" })).status, 400);
  index.push(index[0]);
  assert.equal((await request("", query)).status, 502);
});

test("relay the pinned WASM bytes with or without Content-Length", async t => {
  const bytes = new Uint8Array([0, 97, 115, 109]);
  let declared = true;
  t.mock.method(globalThis, "fetch", async (url: string) => {
    assert.equal(url, release + "no-todo.wasm");
    return new Response(bytes, { headers: declared ? { "Content-Length": "4" } : undefined });
  });
  for (declared of [true, false]) {
    const response = await request("no-todo");
    assert.equal(response.status, 200);
    assert.equal(response.headers.get("content-type"), "application/wasm");
    assert.deepEqual(new Uint8Array(await response.arrayBuffer()), bytes);
  }
});

test("reject empty, oversized and malformed release assets", async t => {
  const assets: [string, Response][] = [
    ["", new Response("")],
    ["", new Response("[]", { headers: { "Content-Length": "-1" } })],
    ["", new Response("[]", { headers: { "Content-Length": "1e1" } })],
    ["", new Response("[]", { headers: { "Content-Length": "5" } })],
    ["", new Response(new Uint8Array((4 << 20) + 1))],
    ["no-todo", new Response("wasm", { headers: { "Content-Length": String((32 << 20) + 1) } })],
  ];
  for (const [id, asset] of assets) {
    const mock = t.mock.method(globalThis, "fetch", async () => asset);
    const response = await request(id);
    mock.mock.restore();
    assert.equal(response.status, 413);
    assert.match((await response.json()).error, /size/);
  }
});

test("stop reading as soon as the actual index bytes exceed the limit", async t => {
  let cancelled = false;
  const body = new ReadableStream({
    start(controller) {
      controller.enqueue(new Uint8Array(4 << 20));
      controller.enqueue(new Uint8Array([0]));
    },
    cancel() { cancelled = true; },
  });
  t.mock.method(globalThis, "fetch", async () => new Response(body, { headers: { "Content-Length": "2" } }));
  assert.equal((await request()).status, 413);
  assert.equal(cancelled, true);
});

test("reject untrusted and chained redirects", async t => {
  let target = "";
  const mock = t.mock.method(globalThis, "fetch", async () => Response.redirect(target, 302));
  for (target of [
    "https://example.com/asset", "http://objects.githubusercontent.com/asset",
    "https://objects.githubusercontent.com.example.com/asset", "https://user@objects.githubusercontent.com/asset",
  ]) {
    assert.equal((await request()).status, 502);
    assert.equal(mock.mock.callCount(), 1);
    mock.mock.resetCalls();
  }
  target = asset;
  assert.equal((await request()).status, 502);
  assert.equal(mock.mock.callCount(), 2);
});
