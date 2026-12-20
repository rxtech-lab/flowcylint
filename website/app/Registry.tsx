"use client";

import { useEffect, useRef, useState } from "react";
import {
  ArrowUpRight, Check, ChevronDown, ChevronLeft, ChevronRight, CirclePlay,
  CloudDownload, Code, Copy, Download, Globe2, LayoutGrid, List,
  Search, Settings2, X,
} from "lucide-react";
import { list, saveModule } from "../lib/download";
import { official, pageSize, portable, repo, type Result, type Rule, type Source } from "../lib/registry";
import { Dialog, languages, RuleIcon, Status } from "./common";
import { SourceManager, loadSources, saveSources } from "./Sources";

function updateURL(query: string, page: number, push = false) {
  const url = new URL(location.href);
  if (query) url.searchParams.set("q", query);
  else url.searchParams.delete("q");
  url.searchParams.set("page", String(page));
  if (push) history.pushState(null, "", url);
  else history.replaceState(null, "", url);
}

export default function Registry() {
  const [sources, setSources] = useState<Source[]>([official]);
  const [source, setSource] = useState<Source>(official);
  const [managing, setManaging] = useState(false);
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [rows, setRows] = useState(false);
  const [data, setData] = useState<Result>();
  const [error, setError] = useState("");
  const [ready, setReady] = useState(false);
  const [status, setStatus] = useState("");
  const [reload, refresh] = useState(0);
  const input = useRef<HTMLInputElement>(null);
  const results = useRef<HTMLElement>(null);

  useEffect(() => {
    const saved = loadSources();
    setSources(saved.sources);
    setSource(saved.active);
    function restore() {
      const params = new URLSearchParams(location.search);
      const raw = params.get("page") ?? "1";
      const value = params.get("q") ?? "";
      const current = /^[1-9]\d*$/.test(raw) && Number(raw) <= 2147483647 ? Number(raw) : 1;
      if (String(current) !== raw) updateURL(value, current);
      setPage(current);
      setQuery(value);
    }
    restore();
    setReady(true);
    function focus(e: KeyboardEvent) {
      if (e.key === "/" && !document.querySelector("dialog[open]") && document.activeElement !== input.current) {
        e.preventDefault();
        input.current?.focus();
      }
    }
    window.addEventListener("keydown", focus);
    window.addEventListener("popstate", restore);
    return () => {
      window.removeEventListener("keydown", focus);
      window.removeEventListener("popstate", restore);
    };
  }, []);

  useEffect(() => {
    if (!ready) return;
    setError("");
    setData(undefined);
    const controller = new AbortController();
    const { signal } = controller;
    const timer = setTimeout(() => {
      list(source, query, page, pageSize, signal).then(result => {
        if (signal.aborted) return;
        const last = Math.max(1, Math.ceil(result.total / pageSize));
        if (page > last) {
          updateURL(query, last);
          setPage(last);
        } else setData(result);
      }).catch(e => {
        if (!signal.aborted) setError(e.message);
      });
    }, query ? 180 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [source, query, page, reload, ready]);

  useEffect(() => {
    if (!status) return;
    const timer = setTimeout(() => setStatus(""), 3500);
    return () => clearTimeout(timer);
  }, [status]);

  function select(next: Source, all = sources, message = "") {
    setSources(all);
    setSource(next);
    search("");
    setManaging(false);
    setStatus(saveSources(all, next) ? message : "Settings are only available in this tab.");
  }
  function changePage(next: number) {
    updateURL(query, next, true);
    setPage(next);
    results.current?.scrollIntoView({ block: "start" });
  }
  function search(value: string) {
    updateURL(value, 1);
    setQuery(value);
    setPage(1);
  }
  const totalPages = data ? Math.ceil(data.total / pageSize) : 0;
  return <>
    <main className="wrap results" id="registry" ref={results}>
      <div className="toolbar row">
        <h1>{query ? "Search results" : "Rule registry"}
          {data && <span className="count">{data.total}</span>}
        </h1>
        <div className="search">
          <Search size={18} />
          <input ref={input} value={query} onChange={e => search(e.target.value)}
            placeholder="Search rules, languages or inputs" aria-label="Search rules" />
          {query ? <button className="icon" aria-label="Clear search" onClick={() => search("")}><X size={17} /></button> : <kbd>/</kbd>}
        </div>
        <div className="tools">
          <label className="source-picker">
            <span>{source.location === "official" ? "Official registry" : source.name}</span>
            <ChevronDown size={15} />
            <select aria-label="Registry" value={source.name} onChange={e => {
              const found = sources.find(s => s.name === e.target.value);
              if (found) select(found);
              else setManaging(true);
            }}>
              {sources.map(s => <option key={s.name} value={s.name}>{s.location === "official" ? "Official registry" : s.name}</option>)}
              <option value="">Manage sources…</option>
            </select>
          </label>
          <button className="secondary sources" aria-label="Sources" title="Manage sources" onClick={() => setManaging(true)}><Settings2 size={17} /><span>Sources</span></button>
          <div className="segment" role="group" aria-label="Rule display">
            <button aria-label="Grid view" aria-pressed={!rows} onClick={() => setRows(false)}><LayoutGrid size={16} /></button>
            <button aria-label="List view" aria-pressed={rows} onClick={() => setRows(true)}><List size={17} /></button>
          </div>
        </div>
      </div>
      {error ? <div className="empty" role="alert"><strong>Couldn’t load {source.name}</strong>
        <span>{error}</span><button className="secondary" onClick={() => refresh(n => n + 1)}>Retry</button></div>
      : !data ? <div className="empty" role="status">{query ? "Searching…" : "Loading rules…"}</div>
      : !data.items.length ? <div className="empty"><Search /><strong>No matching rules</strong>
        {query && <button className="secondary" onClick={() => search("")}>Clear search</button>}</div>
      : <RulePreview rules={data.items} source={source} rows={rows} />}
      {totalPages > 1 && <nav className="pages" aria-label="Pagination">
        <button disabled={page <= 1} aria-label="Previous page" onClick={() => changePage(page - 1)}><ChevronLeft size={18} /></button>
        <span>Page {page} of {totalPages}</span>
        <button disabled={page >= totalPages} aria-label="Next page" onClick={() => changePage(page + 1)}><ChevronRight size={18} /></button>
      </nav>}
      <footer className="row">
        <a href={repo + "/blob/main/docs/plugins.md"}>Build your own rule <ArrowUpRight size={14} /></a>
        <a href="/api/rules">Registry API <ArrowUpRight size={14} /></a>
      </footer>
    </main>
    {managing && <SourceManager sources={sources} source={source} select={select} close={() => setManaging(false)} />}
    <Status message={status} />
  </>;
}

export function RulePreview({ rules, source = official, rows = false }: {
  rules: Rule[]; source?: Source; rows?: boolean;
}) {
  const [detail, show] = useState<Rule>();
  const [status, setStatus] = useState("");
  const [downloading, setDownloading] = useState(false);

  useEffect(() => {
    if (!status || downloading) return;
    const timer = setTimeout(() => setStatus(""), 3500);
    return () => clearTimeout(timer);
  }, [status, downloading]);

  function close() {
    show(undefined);
    if (!downloading) setStatus("");
  }
  async function download(rule: Rule) {
    if (downloading) return;
    setDownloading(true);
    setStatus("Downloading " + rule.id + "…");
    try {
      await saveModule(source, rule);
      setStatus("Checksum verified · " + rule.id + ".wasm");
    } catch (e) {
      setStatus((e as Error).message);
    } finally {
      setDownloading(false);
    }
  }

  return <>
    <div className={rows ? "cards rows" : "cards"}>
      {rules.map(r => <article key={r.id}>
        <div className="title">
          <RuleIcon id={r.id} />
          <div>
            <h3><button onClick={() => show(r)}>{r.id}</button></h3>
            <span className="version">{/^\d/.test(r.version) ? "v" : ""}{r.version}</span>
          </div>
        </div>
        <button className="icon get" aria-label={"Download " + r.id} title="Download WASM" disabled={downloading} onClick={() => download(r)}><Download size={18} /></button>
        <p>{r.description}</p>
        <div className="row meta">
          <span title={languages(r)}><Globe2 size={14} /> {r.languages.length > 2 ? r.languages.length + " languages" : languages(r)}</span>
          {portable(r) ? <a className="link" href={playURL(r, source)}><CirclePlay size={16} /> Try rule</a> :
            <button className="link" onClick={() => show(r)}><Code size={16} /> Use CLI</button>}
        </div>
      </article>)}
    </div>
    {detail ? <Details rule={detail} source={source} close={close}
      download={download} status={status} /> : <Status message={status} />}
  </>;
}

function playURL(rule: Rule, source: Source) {
  const params = new URLSearchParams({ rule: rule.id });
  if (source.location !== "official") params.set("source", source.name);
  return "/playground?" + params;
}

function Details({ rule, source, close, download, status }: {
  rule: Rule; source: Source; close: () => void; download: (rule: Rule) => void; status: string;
}) {
  const [copied, setCopied] = useState(false);
  const command = "flowcylint registry install --rule " + rule.id +
    (source.location === "official" ? "" : " --fetcher " + source.name);
  return <Dialog title={rule.id} close={close}>
    <div className="body">
      <p>{rule.description}</p>
      <dl>
        <dt>Version</dt><dd>{rule.version}</dd>
        <dt>Languages</dt><dd>{languages(rule)}</dd>
        <dt>Severity</dt><dd>{rule.defaultSeverity}</dd>
        <dt>Inputs</dt><dd>{rule.facts.join(", ") || "None"}</dd>
      </dl>
      <h3>Install with the CLI</h3>
      {!portable(rule) && <p>This rule needs local tools to collect its inputs.</p>}
      {source.location !== "official" && <p>First configure the same source in the CLI.</p>}
      <div className="command"><code>{command}</code>
        <button className="icon" aria-label="Copy command" onClick={async () => {
          await navigator.clipboard.writeText(command);
          setCopied(true);
        }}>{copied ? <Check size={18} /> : <Copy size={18} />}</button>
      </div>
      <details><summary>Options schema</summary><pre>{JSON.stringify(rule.schema, null, 2)}</pre></details>
      <details><summary>SHA-256</summary><code>{rule.sha256}</code></details>
    </div>
    <div className="actions">
      <button className="secondary" onClick={() => download(rule)}><CloudDownload size={18} /> Download WASM</button>
      {portable(rule) && <a className="primary" href={playURL(rule, source)}>Try rule</a>}
    </div>
    <Status message={status} />
  </Dialog>;
}
