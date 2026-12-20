import { matchesChecksum, moduleURL, verifiedModule } from "./download";
import type { Report } from "./execute";
import type { Rule, Source } from "./registry";

const memory = new Map<string, ArrayBuffer>();
let host: ArrayBuffer | undefined;

async function loadModule(source: Source, rule: Rule, signal: AbortSignal) {
  signal.throwIfAborted();
  // Apply the same origin checks even when a different source already installed these bytes.
  moduleURL(source, rule);
  const key = "/modules/" + rule.sha256.toLowerCase();
  let cache: Cache | undefined;
  let cached = memory.get(key)?.slice(0);
  if (!cached) {
    try {
      cache = await caches.open("flowcylint.modules.v1");
      cached = await (await cache.match(key))?.arrayBuffer();
    } catch { /* Private browsing can disable Cache Storage. */ }
  }
  if (cached && await matchesChecksum(cached, rule.sha256)) return cached;
  const bytes = await verifiedModule(source, rule, signal);
  signal.throwIfAborted();
  if (!WebAssembly.validate(bytes)) throw new Error("The rule is not a valid WebAssembly module.");
  if (cache) {
    try {
      await cache.put(key, new Response(bytes));
      return bytes;
    } catch { /* Fall back to this tab when storage is full. */ }
  }
  // Bound the fallback to one maximum-sized download. The worker takes ownership of bytes.
  const total = [...memory.values()].reduce((sum, item) => sum + item.byteLength, bytes.byteLength);
  if (total > 32 * 1024 * 1024) memory.clear();
  memory.set(key, bytes.slice(0));
  return bytes;
}

export async function installModule(source: Source, rule: Rule, signal: AbortSignal): Promise<void> {
  await loadModule(source, rule, signal);
  signal.throwIfAborted();
}

async function loadHost(signal: AbortSignal) {
  if (host) return host;
  const response = await fetch("/prepare.wasm", { signal });
  if (!response.ok) throw new Error("The browser host is unavailable.");
  host = await response.arrayBuffer();
  return host;
}

export async function runRule(
  source: Source, rule: Rule, files: Record<string, string>, options: object, cancel: AbortSignal,
): Promise<Report> {
  cancel.throwIfAborted();
  const job = new AbortController();
  const signal = AbortSignal.any([cancel, job.signal]);
  const timer = setTimeout(() => job.abort(new Error("The rule timed out after 30 seconds.")), 30000);
  let worker: Worker | undefined;
  try {
    return await new Promise<Report>((resolve, reject) => {
      signal.onabort = () => reject(signal.reason);
      Promise.all([loadHost(signal), loadModule(source, rule, signal)]).then(([host, plugin]) => {
        signal.throwIfAborted();
        worker = new Worker(new URL("./lint.worker.ts", import.meta.url), { type: "module" });
        worker.onmessage = ({ data }) => data.report ? resolve(data.report) : reject(new Error(data.error));
        worker.onerror = e => reject(new Error(e.message || "The WASM worker stopped unexpectedly."));
        worker.onmessageerror = () => reject(new Error("Could not read the WASM worker response."));
        worker.postMessage({ host, plugin, workspace: { files, rule, options } }, [plugin]);
      }).catch(reject);
    });
  } finally {
    signal.onabort = null;
    clearTimeout(timer);
    job.abort();
    worker?.terminate();
  }
}
