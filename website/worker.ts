import { checkRules } from "./lib/download";
import { search, validID, validRelease, type Rule } from "./lib/registry";

const cors = { "Access-Control-Allow-Origin": "*" };
const failure = (error: string, status: number) => Response.json({ error }, { status, headers: cors });

export async function api(request: Request, catalog: () => Promise<Rule[]>) {
  const { pathname, searchParams } = new URL(request.url);
  if (request.method === "OPTIONS") {
    return new Response(null, { status: 204, headers: { ...cors, "Access-Control-Allow-Methods": "GET" } });
  }
  if (request.method !== "GET") return failure("Use GET", 405);
  if (pathname === "/api/releases") return release(searchParams);
  if (pathname !== "/api/rules") return failure("Unknown endpoint", 404);

  return page(await catalog(), searchParams);
}

function page(index: Rule[], params: URLSearchParams, headers: HeadersInit = cors) {
  try {
    return Response.json(search(index, params), { headers });
  } catch (error) {
    return failure((error as Error).message, 400);
  }
}

// GitHub can send a chunked response. Enforce the cap on the actual bytes
// before returning success, even when a Content-Length was provided.
async function readAsset(response: Response, limit: number) {
  if (!response.body) return null;
  const declared = response.headers.get("content-length");
  if (declared !== null && (!/^\d+$/.test(declared) || Number(declared) < 1 || Number(declared) > limit)) {
    await response.body.cancel();
    return null;
  }
  const reader = response.body.getReader();
  const chunks: Uint8Array<ArrayBuffer>[] = [];
  let size = 0;
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    size += value.byteLength;
    if (size > limit) {
      await reader.cancel();
      return null;
    }
    chunks.push(value);
  }
  if (!size || (declared !== null && !response.headers.has("content-encoding") && size !== Number(declared)))
    return null;
  return new Blob(chunks);
}

// GitHub release assets are cross-origin. Only relay a pinned public release's
// index or named WASM file. Never forward user headers or arbitrary URLs.
async function release(params: URLSearchParams) {
  const repo = params.get("repo") ?? "";
  const id = params.get("id");
  if (!validRelease.test(repo) || (id !== null && !validID.test(id)))
    return failure("Invalid release or rule", 400);
  const [path, tag] = repo.split(":");
  const asset = id ? id + ".wasm" : "flowcylint-registry.json";
  const init: RequestInit = {
    headers: { "User-Agent": "FlowcyLint registry" },
    redirect: "manual",
    signal: AbortSignal.timeout(20000),
  };
  try {
    let upstream = await fetch("https://github.com/" + path + "/releases/download/" + tag + "/" + asset, init);
    const location = upstream.headers.get("location");
    if (location && [301, 302, 303, 307, 308].includes(upstream.status)) {
      await upstream.body?.cancel();
      const target = new URL(location);
      if (target.username || target.password ||
        !["https://release-assets.githubusercontent.com", "https://objects.githubusercontent.com"].includes(target.origin))
        return failure("Unexpected GitHub redirect", 502);
      upstream = await fetch(target, init);
    }
    if (upstream.status !== 200) {
      await upstream.body?.cancel();
      return failure("Release asset unavailable", 502);
    }
    const body = await readAsset(upstream, (id ? 32 : 4) * 1024 * 1024);
    if (!body) return failure("Unsupported release asset size", 413);
    const headers = {
      ...cors,
      "Content-Type": id ? "application/wasm" : "application/json",
      "X-Content-Type-Options": "nosniff",
      "Cache-Control": "public, max-age=300",
      "Content-Security-Policy": "default-src 'none'",
    };
    // A plain index request still returns the full manifest for the playground.
    if (!id && (params.has("page") || params.has("pageSize") || params.has("q"))) {
      const index = JSON.parse(await body.text());
      checkRules(index);
      return page(index, params, headers);
    }
    return new Response(body, { headers });
  } catch {
    return failure("Could not fetch the GitHub release", 502);
  }
}

export default {
  async fetch(request: Request, env: { ASSETS: { fetch: typeof fetch } }) {
    const url = new URL(request.url);
    if (!url.pathname.startsWith("/api/")) return env.ASSETS.fetch(request);
    return api(request, async () => {
      const response = await env.ASSETS.fetch(new URL("/registry/index.json", url));
      if (!response.ok) throw new Error("Missing registry index");
      return (await response.json()) as Rule[];
    });
  },
};
