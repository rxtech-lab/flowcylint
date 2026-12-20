import { strict as assert } from "node:assert";
import { test } from "node:test";
import { api } from "../worker";
import { catalog, list, moduleURL } from "../lib/download";
import { parseReport } from "../lib/execute";
import { registryBase, type Result, type Rule, type Source } from "../lib/registry";

const index = [
  { id: "naming", languages: ["go", "swift"], facts: ["roots"], schema: { title: "Conventions" } },
  { id: "lsp-go", languages: ["go"], facts: ["lsp.diagnostics"], schema: {} },
] as Rule[];
function query(url: string) {
  return api(new Request("https://lint.flowcy.dev/api/" + url), async () => index);
}

test("search matches languages, rule IDs, input facts and titles, then paginates", async () => {
  assert.deepEqual(await (await query("rules?q=GO&page=2&pageSize=1")).json(), {
    total: 2, page: 2, pageSize: 1, items: [index[1]],
  });
  for (const key of ["Nami", "roots", "conventions"])
    assert.deepEqual((await (await query("rules?q=" + key)).json()).items, [index[0]]);
  assert.deepEqual((await (await query("rules?id=lsp-go")).json()).items, [index[1]]);
  assert.deepEqual((await (await query("rules?page=42")).json()).items, []);
});

test("invalid page bounds and malformed GitHub paths are rejected", async () => {
  for (const params of ["page=0", "page=2.5", "pageSize=101", "pageSize=abc", "pageSize=-2"])
    assert.equal((await query("rules?" + params)).status, 400);
  for (const repo of ["../a:v1", "org/repo:v1/bad", "org/repo:v1&id=../file"])
    assert.equal((await query("releases?repo=" + repo)).status, 400);
});

test("registry paths support subdirectories but never a foreign origin", () => {
  const source: Source = { name: "local", location: "registry", url: "http://localhost:9000/base" };
  assert.equal(moduleURL(source, { ...index[0], downloadUrl: "plugin.wasm" }), "http://localhost:9000/base/plugin.wasm");
  assert.throws(() => moduleURL(source, { ...index[0], downloadUrl: "//evil.example/plugin.wasm" }));
  assert.throws(() => registryBase("http://example.test"));
});

const custom: Source = { name: "team", location: "registry", url: "https://example.test/base" };
const release: Source = { name: "tag", location: "release", repo: "team/checks:v1" };
const rule: Rule = {
  ...index[0], interfaceVersion: 1, version: "1", description: "Check names in Go & Swift", defaultEnabled: true,
  defaultSeverity: "error", schema: { type: "object" }, sha256: "a".repeat(64), downloadUrl: "naming.wasm",
};

test("the playground reads a validated index from each named source", async t => {
  const entries = [rule];
  const urls: string[] = [];
  t.mock.method(globalThis, "fetch", async (url: string | URL) => {
    urls.push(String(url));
    return Response.json(entries);
  });
  assert.deepEqual(await catalog(custom), entries);
  assert.deepEqual(await catalog(release), entries);
  assert.deepEqual(urls, ["https://example.test/base/registry/index.json", "/api/releases?repo=team%2Fchecks%3Av1"]);
  entries.push(rule);
  await assert.rejects(catalog(custom), /invalid v1 rule/);
});

test("registry and release lists request server pages and reject stale pagination", async t => {
  const urls: URL[] = [];
  const result: Result = { items: [rule], total: 10, page: 2, pageSize: 9 };
  t.mock.method(globalThis, "fetch", async (url: string | URL) => {
    urls.push(new URL(url, "https://lint.flowcy.dev"));
    return Response.json(result);
  });
  for (const source of [custom, release])
    assert.deepEqual(await list(source, "go & swift", 2, 9), result);
  assert.deepEqual(urls.map(url => url.origin + url.pathname), [
    "https://example.test/base/api/rules", "https://lint.flowcy.dev/api/releases",
  ]);
  assert.equal(urls[1].searchParams.get("repo"), release.repo);
  for (const { searchParams } of urls) {
    assert.equal(searchParams.get("q"), "go & swift");
    assert.equal(searchParams.get("page"), "2");
    assert.equal(searchParams.get("pageSize"), "9");
  }
  await assert.rejects(list(release, "", 1, 9), /invalid pagination/);
  await assert.rejects(list(custom, "", 2, 10), /invalid pagination/);
});

test("parseReport accepts valid v1 reports and rejects malformed plugin output", () => {
  assert.deepEqual(parseReport("{}"), { findings: [], coverage: [] });
  assert.deepEqual(parseReport('{"findings":[{"path":"a.ts","message":"too long","range":{"start":{"line":3}}}],"coverage":null}'), {
    findings: [{ path: "a.ts", message: "too long", range: { start: { line: 3 } } }],
    coverage: [],
  });
  for (const malformed of [
    "", "{bad", "null", "[]", '"ok"', "42", "true",
    '{"findings":"nope"}', '{"findings":[null]}', '{"findings":[{"path":"a.ts"}]}',
    '{"findings":[{"path":"a.ts","message":"x","range":"bad"}]}',
    '{"findings":[{"path":"a.ts","message":"x","range":{"start":{"line":-1}}}]}',
    '{"coverage":[{"path":1,"message":"x"}]}',
  ]) {
    assert.throws(() => parseReport(malformed), /Invalid v1 plugin response/);
  }
});
