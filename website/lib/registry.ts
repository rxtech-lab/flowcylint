export type Source =
  | { name: "official"; location: "official" }
  | { name: string; location: "registry"; url: string }
  | { name: string; location: "release"; repo: string };

export const repo = "https://github.com/rxtech-lab/flowcylint";
export const official: Source = { name: "official", location: "official" };
export const pageSize = 9;
export const validID = /^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$/;
export const validRelease = /^[a-zA-Z0-9-]+\/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*:[a-zA-Z0-9_][a-zA-Z0-9_.+-]*$/;

export type Rule = {
  id: string;
  interfaceVersion: 1;
  version: string;
  description: string;
  defaultEnabled: boolean;
  defaultSeverity: "error" | "warning";
  languages: string[];
  facts: string[];
  schema: {
    type: "object";
    title?: string;
    properties?: Record<string, { default?: unknown; title?: string; type?: string }>;
  };
  sha256: string;
  downloadUrl: string;
};

export type Result = { items: Rule[]; total: number; page: number; pageSize: number };

export function search(index: Rule[], params: URLSearchParams): Result {
  function integer(key: string, fallback: number, max: number) {
    const raw = params.get(key);
    if (raw === null) return fallback;
    if (!/^[1-9][0-9]*$/.test(raw) || Number(raw) > max)
      throw new Error("Invalid " + key);
    return Number(raw);
  }
  const page = integer("page", 1, 2147483647);
  const limit = integer("pageSize", 20, 100);
  const query = params.get("q")?.trim().toLowerCase();
  const id = params.get("id");
  const items = index.filter(rule => {
    if (id && id !== rule.id) return false;
    return !query || [rule.id, rule.description, rule.schema.title, ...rule.languages, ...rule.facts]
      .some(text => text?.toLowerCase().includes(query));
  });
  return { items: items.slice((page - 1) * limit, page * limit), total: items.length, page, pageSize: limit };
}

export function portable(rule: Rule) {
  return !rule.id.startsWith("lsp-") && !["boundaries", "native", "swiftui-missing-environment"].includes(rule.id)
    && rule.facts.every(f => ["files", "dirs", "roots", "file.lines", "file.content"].includes(f)
      || (rule.id === "go-structure" && f.startsWith("go."))
      || (rule.id === "layout" && f === "configuration.jsonKeys"));
}

export function registryBase(value: string) {
  const url = new URL(value);
  const local = ["localhost", "127.0.0.1", "[::1]"].includes(url.hostname);
  if (!(url.protocol === "https:" || (local && url.protocol === "http:"))
    || url.username || url.password || url.search || url.hash)
    throw new Error("Use a registry HTTPS URL without credentials, a query or a fragment.");
  if (!url.pathname.endsWith("/")) url.pathname += "/";
  return url;
}
