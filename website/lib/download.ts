import { registryBase, validID, validRelease, type Rule, type Source, type Result } from "./registry";

function releaseURL(repo: string, id?: string) {
  if (!validRelease.test(repo)) throw new Error("Invalid GitHub release.");
  return "/api/releases?" + new URLSearchParams(id ? { repo, id } : { repo });
}

function base(source: Exclude<Source, { location: "release" }>) {
  return source.location === "registry" ? registryBase(source.url) : new URL("/", location.href);
}

export function checkRules(items: Rule[]) {
  const strings = (items: unknown) => Array.isArray(items) && items.every(x => typeof x === "string");
  const ids = new Set<string>();
  if (!Array.isArray(items)) throw new Error("Invalid registry format.");
  for (const rule of items) {
    if (!rule || rule.interfaceVersion !== 1 || typeof rule.id !== "string" || !validID.test(rule.id)
      || ids.has(rule.id) || !strings(rule.languages) || !strings(rule.facts)
      || typeof rule.version !== "string" || typeof rule.downloadUrl !== "string"
      || !["error", "warning"].includes(rule.defaultSeverity) || typeof rule.description !== "string"
      || rule.schema?.type !== "object" || (rule.schema.title != null && typeof rule.schema.title !== "string")
      || !/^[a-f0-9]{64}$/i.test(rule.sha256)) {
      throw new Error("The registry returned an invalid v1 rule.");
    }
    ids.add(rule.id);
  }
}

async function read(url: string | URL, max: number, signal?: AbortSignal) {
  const response = await fetch(url, {
    signal: signal ? AbortSignal.any([signal, AbortSignal.timeout(30000)]) : AbortSignal.timeout(30000),
    credentials: "omit", redirect: "error",
  });
  if (!response.ok || !response.body) throw new Error("Could not load the registry asset (HTTP " + response.status + ").");
  const reader = response.body.getReader();
  const chunks: Uint8Array<ArrayBuffer>[] = [];
  let length = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    length += value.byteLength;
    if (length > max) {
      await reader.cancel();
      throw new Error("Registry response exceeds the size limit.");
    }
    chunks.push(value);
  }
  return new Blob(chunks);
}

export async function catalog(source: Source, signal?: AbortSignal): Promise<Rule[]> {
  const url = source.location === "release" ? releaseURL(source.repo) : new URL("registry/index.json", base(source));
  const data = JSON.parse(await (await read(url, 4 * 1024 * 1024, signal)).text());
  checkRules(data);
  return data;
}

export async function list(source: Source, q: string, page: number, limit: number, signal?: AbortSignal): Promise<Result> {
  const params = new URLSearchParams({ q, page: String(page), pageSize: String(limit) });
  const url = source.location === "release"
    ? releaseURL(source.repo) + "&" + params
    : new URL("api/rules?" + params, base(source));
  const data = JSON.parse(await (await read(url, 4 * 1024 * 1024, signal)).text());
  checkRules(data.items);
  if (!Number.isSafeInteger(data.total) || data.total < data.items.length || data.items.length > limit
    || data.page !== page || data.pageSize !== limit)
    throw new Error("The registry returned invalid pagination.");
  return data;
}

export function moduleURL(source: Source, rule: Rule) {
  if (source.location === "release") return releaseURL(source.repo, rule.id);
  const root = base(source);
  const url = new URL(rule.downloadUrl, root);
  if (url.origin !== root.origin || url.protocol !== root.protocol || url.username || url.password)
    throw new Error("The rule must come from the selected registry.");
  return url.href;
}

export async function matchesChecksum(data: ArrayBuffer, sha256: string) {
  const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", data));
  return Array.from(hash, b => b.toString(16).padStart(2, "0")).join("") === sha256.toLowerCase();
}

export async function verifiedModule(source: Source, rule: Rule, signal?: AbortSignal) {
  const data = await (await read(moduleURL(source, rule), 32 * 1024 * 1024, signal)).arrayBuffer();
  if (!await matchesChecksum(data, rule.sha256))
    throw new Error("The module checksum does not match. Reload the catalog and try again.");
  return data;
}

export async function saveModule(source: Source, rule: Rule): Promise<void> {
  const bytes = await verifiedModule(source, rule);
  const link = document.createElement("a");
  link.href = URL.createObjectURL(new Blob([bytes], { type: "application/wasm" }));
  link.download = rule.id + ".wasm";
  link.click();
  setTimeout(() => URL.revokeObjectURL(link.href), 10000);
}
