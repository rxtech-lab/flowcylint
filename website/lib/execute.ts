import { ConsoleStdout, File, OpenFile, WASI } from "@bjorn3/browser_wasi_shim";
import type { Rule } from "./registry";

export type Workspace = { rule: Rule; files: Record<string, string>; options: object };
export type Position = { line?: number; character?: number };
export type Issue = {
  path: string;
  message: string;
  severity?: string;
  range?: { start?: Position; end?: Position };
};
export type Report = { findings: Issue[]; coverage: Issue[] };

async function invoke(bytes: ArrayBuffer, json: string, prepare = false) {
  const input = new OpenFile(new File(new TextEncoder().encode(json), { readonly: true }));
  function capture(budget: number, message: string) {
    const decoder = new TextDecoder();
    let data = "";
    const fd = new ConsoleStdout(chunk => {
      budget -= chunk.length;
      if (budget < 0) throw new Error(message);
      data += decoder.decode(chunk, { stream: true });
    });
    return { fd, read: () => data + decoder.decode() };
  }
  // The host may encode 16 MiB of file.content as six-byte JSON escapes.
  // Keep the guest's own stdout and stderr limits aligned with the CLI.
  const out = prepare
    ? capture(100 << 20, "Prepared rule input exceeded 100 MiB.")
    : capture(16 << 20, "Rule output exceeded 16 MiB.");
  const err = capture(64 << 10, "Diagnostic log exceeded 64 KiB.");
  const wasi = new WASI(["flowcylint"], [], [input, out.fd, err.fd], { debug: false });
  const { instance } = await WebAssembly.instantiate(bytes, { wasi_snapshot_preview1: wasi.wasiImport });
  const status = wasi.start(instance as Parameters<typeof wasi.start>[0]);
  if (status !== 0) throw new Error(err.read().slice(0, 1000) || "Plugin exited with status " + status);
  return out.read();
}

function validRange(range: unknown) {
  if (range === undefined || range === null) return true;
  if (typeof range !== "object" || Array.isArray(range)) return false;
  const start = (range as Record<string, unknown>).start;
  if (start === undefined || start === null) return true;
  if (typeof start !== "object" || Array.isArray(start)) return false;
  const line = (start as Record<string, unknown>).line;
  return line === undefined || (typeof line === "number" && Number.isInteger(line) && line >= 0);
}

export function parseReport(raw: string): Report {
  let report: unknown;
  try {
    report = JSON.parse(raw);
  } catch {
    throw new Error("Invalid v1 plugin response.");
  }
  if (!report || typeof report !== "object" || Array.isArray(report)) {
    throw new Error("Invalid v1 plugin response.");
  }
  const data = report as Record<string, unknown>;
  function issues(value: unknown) {
    if (value === null || value === undefined) return [];
    if (!Array.isArray(value) || !value.every(item =>
      item && typeof item === "object" && !Array.isArray(item)
      && typeof (item as Record<string, unknown>).path === "string"
      && typeof (item as Record<string, unknown>).message === "string"
      && validRange((item as Record<string, unknown>).range),
    )) {
      throw new Error("Invalid v1 plugin response.");
    }
    return value as Issue[];
  }
  return { findings: issues(data.findings), coverage: issues(data.coverage) };
}

export async function execute(host: ArrayBuffer, plugin: ArrayBuffer, workspace: Workspace): Promise<Report> {
  const payload = await invoke(host, JSON.stringify(workspace), true);
  return parseReport(await invoke(plugin, payload));
}
