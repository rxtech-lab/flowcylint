"use client";

import { useEffect, useRef, useState } from "react";
import {
  CircleAlert, CircleCheck, Download, File, Pencil, Play, Plus,
  Server, Trash2, X,
} from "lucide-react";
import { saveModule } from "../lib/download";
import type { Issue, Report } from "../lib/execute";
import { runRule } from "../lib/playground";
import type { Rule, Source } from "../lib/registry";
import { Dialog, RuleIcon, Status } from "./common";
import CodeEditor from "./playground/CodeEditor";
import type { EditorMarker } from "./playground/MonacoEditor";
import RuleInstaller from "./playground/RuleInstaller";
import SchemaForm from "./playground/SchemaForm";
import "./playground/playground.css";

type Files = Record<string, string>;
type InstalledEntry = { id: string; enabled: boolean };
type RuleOutcome = { ruleId: string; report?: Report; error?: string };

function sampleFiles(rule: Rule): Files {
  if (rule.id === "go-structure") {
    return { "main.go": 'package main\n\nfunc Welcome() string {\n  return "Welcome!"\n}\n' };
  }
  return {
    "src/UserName.ts": "export function greet(name: string) {\n  const message = 'Hello, ' + name\n  return message.trim()\n}\n",
    "src/index.ts": "export { greet } from './UserName'\n",
    "package.json": '{\n  "name": "hello"\n}\n',
  };
}

function sampleOptions(rule: Rule): string {
  switch (rule.id) {
    case "max-file-lines": return JSON.stringify({ maxLines: 3 }, null, 2);
    case "max-folder-files": return JSON.stringify({ maxFiles: 1 }, null, 2);
    case "naming": return JSON.stringify({ presets: { typescript: { files: "kebab-case" } } }, null, 2);
    case "layout": return JSON.stringify({ requiredFiles: ["README.md"] }, null, 2);
    case "go-structure": return JSON.stringify({ publicComments: true }, null, 2);
    default: return "{}";
  }
}

function installedKey(source: Source) {
  return "flowcylint.installed.v1." + JSON.stringify(source);
}

function optionsKey(source: Source, rule: Rule) {
  return "flowcylint.options.v1." + JSON.stringify([source, rule.id, rule.version]);
}

function readSavedOptions(source: Source, rule: Rule): string {
  try {
    const saved = localStorage.getItem(optionsKey(source, rule));
    if (saved) return saved;
  } catch { /* Storage may be disabled. */ }
  return sampleOptions(rule);
}

function loadInitialWorkspace(source: Source, rule: Rule, catalog: Rule[], requested: boolean) {
  const byId = new Map(catalog.map(r => [r.id, r]));
  const entries: InstalledEntry[] = [];
  const seen = new Set<string>();
  try {
    const raw = JSON.parse(localStorage.getItem(installedKey(source)) || "[]");
    if (Array.isArray(raw)) {
      for (const item of raw) {
        if (item && typeof item.id === "string" && typeof item.enabled === "boolean"
          && byId.has(item.id) && !seen.has(item.id)) {
          seen.add(item.id);
          entries.push({ id: item.id, enabled: item.enabled });
        }
      }
    }
  } catch { /* Storage may be disabled or malformed. */ }

  if (!entries.length) {
    entries.push({ id: rule.id, enabled: true });
  } else if (!seen.has(rule.id)) {
    entries.push({ id: rule.id, enabled: true });
  } else if (requested) {
    for (const entry of entries) {
      if (entry.id === rule.id) entry.enabled = true;
    }
  }

  const optionsByRule: Record<string, string> = {};
  for (const entry of entries) {
    const item = byId.get(entry.id);
    if (item) optionsByRule[entry.id] = readSavedOptions(source, item);
  }
  return { entries, optionsByRule };
}

function fileBadge(path: string) {
  const ext = path.split(".").pop()?.toLowerCase() ?? "";
  switch (ext) {
    case "ts": case "tsx": return "TypeScript";
    case "js": case "jsx": return "JavaScript";
    case "go": return "Go";
    case "swift": return "Swift";
    case "py": return "Python";
    case "json": return "JSON";
    case "yaml": case "yml": return "YAML";
    case "md": return "Markdown";
    default: return ext ? ext.toUpperCase() : "Text";
  }
}

function isValidJSONObject(text: string) {
  try {
    const parsed = JSON.parse(text);
    return !!parsed && typeof parsed === "object" && !Array.isArray(parsed);
  } catch {
    return false;
  }
}

export default function Playground({ rule, source, catalog, requested = false }: {
  rule: Rule; source: Source; catalog: Rule[]; requested?: boolean;
}) {
  const byId = new Map(catalog.map(r => [r.id, r]));
  const [initial] = useState(() => loadInitialWorkspace(source, rule, catalog, requested));
  const [installed, setInstalled] = useState<InstalledEntry[]>(initial.entries);
  const [selectedRuleId, setSelectedRuleId] = useState<string>(rule.id);
  const [optionsByRule, setOptionsByRule] = useState<Record<string, string>>(initial.optionsByRule);
  const [files, setFiles] = useState<Files>(() => sampleFiles(rule));
  const [activeFile, setActiveFile] = useState<string>(() => Object.keys(sampleFiles(rule))[0]);
  const [jumpLine, setJumpLine] = useState<{ number: number } | undefined>();
  const [editFile, setEditFile] = useState<"new" | "rename" | null>(null);
  const [installing, setInstalling] = useState(false);
  const [outcomes, setOutcomes] = useState<RuleOutcome[] | null>(null);
  const [diagOpen, setDiagOpen] = useState(false);
  const [running, setRunning] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const [message, setMessage] = useState("");
  const [storageWarning, warn] = useState(false);
  const runAbort = useRef<AbortController | null>(null);

  useEffect(() => () => runAbort.current?.abort(), []);
  useEffect(() => {
    if (!message || running || downloading) return;
    const timeout = setTimeout(() => setMessage(""), 2800);
    return () => clearTimeout(timeout);
  }, [message, running, downloading]);

  const activeRule = byId.get(selectedRuleId) ?? rule;
  const activeOptions = optionsByRule[activeRule.id] ?? sampleOptions(activeRule);
  const enabledEntries = installed.filter(entry => entry.enabled && byId.has(entry.id));
  const availableToInstall = catalog.filter(r => !installed.some(entry => entry.id === r.id));

  function persistInstalled(next: InstalledEntry[]) {
    try {
      localStorage.setItem(installedKey(source), JSON.stringify(next));
    } catch {
      warn(true);
    }
  }

  function persistOptions(target: Rule, text: string) {
    try {
      localStorage.setItem(optionsKey(source, target), text);
    } catch {
      warn(true);
    }
  }

  function clearResults() {
    setOutcomes(null);
    setDiagOpen(false);
  }

  function updateOptions(target: Rule, text: string) {
    clearResults();
    setOptionsByRule(prev => ({ ...prev, [target.id]: text }));
    if (isValidJSONObject(text)) persistOptions(target, text);
  }

  function toggleRule(id: string, enabled: boolean) {
    clearResults();
    const next = installed.map(entry => entry.id === id ? { ...entry, enabled } : entry);
    setInstalled(next);
    persistInstalled(next);
  }

  function removeRule(id: string) {
    if (installed.length <= 1) return;
    clearResults();
    const next = installed.filter(entry => entry.id !== id);
    setInstalled(next);
    persistInstalled(next);
    if (selectedRuleId === id) setSelectedRuleId(next[0].id);
    setMessage("Removed " + id);
  }

  function handleInstalled(added: Rule) {
    clearResults();
    const next = installed.some(entry => entry.id === added.id)
      ? installed.map(entry => entry.id === added.id ? { ...entry, enabled: true } : entry)
      : [...installed, { id: added.id, enabled: true }];
    const opts = optionsByRule[added.id] ?? readSavedOptions(source, added);
    setInstalled(next);
    setOptionsByRule(prev => ({ ...prev, [added.id]: opts }));
    setSelectedRuleId(added.id);
    setInstalling(false);
    persistInstalled(next);
    if (isValidJSONObject(opts)) persistOptions(added, opts);
    setMessage("Installed " + added.id);
  }

  async function download(target: Rule) {
    if (downloading) return;
    setDownloading(true);
    setMessage("Downloading " + target.id + "…");
    try {
      await saveModule(source, target);
      setMessage("Checksum verified · " + target.id + ".wasm");
    } catch (error) {
      setMessage((error as Error).message);
    } finally {
      setDownloading(false);
    }
  }

  async function run() {
    if (running || !enabledEntries.length) return;
    runAbort.current?.abort();
    const controller = new AbortController();
    runAbort.current = controller;
    setRunning(true);
    setOutcomes(null);
    setMessage("");

    try {
      const results = await Promise.all(enabledEntries.map(async (entry): Promise<RuleOutcome> => {
        const target = byId.get(entry.id)!;
        const raw = optionsByRule[target.id] ?? sampleOptions(target);
        let params: unknown;
        try {
          params = JSON.parse(raw);
        } catch (error) {
          return { ruleId: target.id, error: (error as Error).message || "Invalid JSON options." };
        }
        if (!params || typeof params !== "object" || Array.isArray(params)) {
          return { ruleId: target.id, error: "Options must be a JSON object." };
        }
        try {
          const report = await runRule(source, target, files, params, controller.signal);
          persistOptions(target, raw);
          return { ruleId: target.id, report };
        } catch (error) {
          return { ruleId: target.id, error: (error as Error).message || "Rule execution failed." };
        }
      }));
      if (!controller.signal.aborted) setOutcomes(results);
    } finally {
      if (runAbort.current === controller) runAbort.current = null;
      setRunning(false);
    }
  }

  function outcomeFor(id: string) {
    return outcomes?.find(item => item.ruleId === id);
  }

  function jumpToIssue(issue: Issue) {
    if (Object.hasOwn(files, issue.path)) {
      setActiveFile(issue.path);
      const line = issue.range?.start?.line;
      if (typeof line === "number" && Number.isInteger(line) && line >= 0) {
        setJumpLine({ number: line + 1 });
      }
    }
  }

  const allErrors = outcomes?.filter(o => o.error) ?? [];
  const allIssues: { ruleId: string; issue: Issue }[] = [];
  const issueCountByFile = new Map<string, number>();
  for (const outcome of outcomes ?? []) {
    if (!outcome.report) continue;
    for (const issue of [...outcome.report.findings, ...outcome.report.coverage]) {
      allIssues.push({ ruleId: outcome.ruleId, issue });
      if (issue.path) {
        issueCountByFile.set(issue.path, (issueCountByFile.get(issue.path) ?? 0) + 1);
      }
    }
  }
  const orderedIssues = [
    ...allIssues.filter(({ issue }) => issue.path === activeFile),
    ...allIssues.filter(({ issue }) => issue.path !== activeFile),
  ];
  const activeFileMarkers: EditorMarker[] = allIssues
    .filter(({ issue }) => issue.path === activeFile)
    .map(({ ruleId, issue }) => ({
      ruleId,
      message: issue.message,
      startLine: typeof issue.range?.start?.line === "number" ? issue.range.start.line + 1 : 1,
      startColumn: typeof issue.range?.start?.character === "number" ? issue.range.start.character + 1 : undefined,
      endLine: typeof issue.range?.end?.line === "number" ? issue.range.end.line + 1 : undefined,
      endColumn: typeof issue.range?.end?.character === "number" ? issue.range.end.character + 1 : undefined,
      severity: issue.severity?.toLowerCase() === "warning" ? "warning" : "error",
    }));
  const totalProblems = allErrors.length + allIssues.length;
  const optionsValid = isValidJSONObject(activeOptions);

  return <div className="play-shell">
    <div className="play-bar">
      <div className="play-bar-meta">
        <span className="source-badge">
          <Server size={14} />
          {source.location === "official" ? "Official registry" : source.name}
        </span>
        <span className="play-hint">
          {enabledEntries.length} of {installed.length} {installed.length === 1 ? "rule" : "rules"} enabled · Virtual files stay in this tab
        </span>
      </div>
      <div className="play-bar-actions">
        <button className="secondary" disabled={running || availableToInstall.length === 0}
          onClick={() => setInstalling(true)}>
          <Plus size={16} /> Install rule
        </button>
        <button className="primary" disabled={running || enabledEntries.length === 0} onClick={run}>
          <Play size={15} fill="currentColor" /> Run lint
        </button>
      </div>
    </div>

    <div className="workbench">
      <aside className="rail" aria-label="Workspace navigation">
        <section className="rail-section">
          <div className="pane-head">
            <div className="head-left">
              <strong>Rules</strong>
              <span className="pane-count">{enabledEntries.length}/{installed.length}</span>
            </div>
            <button className="icon" aria-label="Add rule" title="Install rule"
              disabled={running || availableToInstall.length === 0}
              onClick={() => setInstalling(true)}>
              <Plus size={16} />
            </button>
          </div>
          <div className="rail-list rules-list">
            {installed.map(entry => {
              const item = byId.get(entry.id);
              if (!item) return null;
              const result = outcomeFor(item.id);
              const count = result?.report ? result.report.findings.length + result.report.coverage.length : 0;
              const selected = item.id === activeRule.id;
              return <div key={item.id}
                className={"rule-row" + (selected ? " selected" : "") + (!entry.enabled ? " disabled" : "")}>
                <input type="checkbox" aria-label={"Enable " + item.id}
                  checked={entry.enabled} disabled={running}
                  onChange={e => toggleRule(item.id, e.target.checked)} />
                <button type="button" className="rule-select" aria-pressed={selected}
                  onClick={() => setSelectedRuleId(item.id)}>
                  {item.id}
                </button>
                {result?.error ? <span className="rule-badge err" title="Error">!</span>
                  : result?.report ? <span className={"rule-badge " + (count > 0 ? "warn" : "ok")}>{count}</span>
                  : null}
                <div className="rule-row-actions">
                  <button type="button" className="mini-icon" aria-label={"Download " + item.id}
                    title={"Download " + item.id + ".wasm"} disabled={downloading}
                    onClick={() => download(item)}>
                    <Download size={14} />
                  </button>
                  {installed.length > 1 && <button type="button" className="mini-icon"
                    aria-label={"Remove " + item.id} title={"Remove " + item.id} disabled={running}
                    onClick={() => removeRule(item.id)}>
                    <X size={14} />
                  </button>}
                </div>
              </div>;
            })}
          </div>
        </section>

        <section className="rail-section">
          <div className="pane-head">
            <div className="head-left">
              <strong>Files</strong>
              <span className="pane-count">{Object.keys(files).length}</span>
            </div>
            <button className="icon" aria-label="Add file" title="Add file" disabled={running}
              onClick={() => setEditFile("new")}>
              <Plus size={16} />
            </button>
          </div>
          <div className="rail-list">
            {Object.keys(files).map(name => {
              const count = issueCountByFile.get(name) ?? 0;
              return <button type="button" className="file-btn" key={name}
                aria-pressed={name === activeFile}
                onClick={() => { setActiveFile(name); setJumpLine(undefined); }}>
                <File size={14} />
                <span className="file-name">{name}</span>
                {count > 0 && <span className="rule-badge err">{count}</span>}
              </button>;
            })}
          </div>
        </section>
      </aside>

      <section className="code-pane" aria-label="Code editor">
        <div className="pane-head">
          <div className="head-left">
            <strong>{activeFile}</strong>
            <span className="lang-pill">{fileBadge(activeFile)}</span>
            {outcomes && (
              <div
                className={"diagnostics" + (diagOpen ? " open" : "")}
                aria-live="polite"
                onMouseLeave={() => setDiagOpen(false)}
              >
                <button
                  type="button"
                  className={"diag-pill " + (totalProblems > 0 ? "err" : "clean")}
                  aria-expanded={diagOpen}
                  aria-label={totalProblems > 0
                    ? `${totalProblems} ${totalProblems === 1 ? "error" : "errors"}`
                    : "No findings"}
                  onClick={() => setDiagOpen(open => !open)}
                >
                  {totalProblems > 0 ? <CircleAlert size={13} /> : <CircleCheck size={13} />}
                  <span>{totalProblems}</span>
                </button>
                <div className="diag-popover" role="region" aria-label="Lint diagnostics">
                  {totalProblems === 0 ? (
                    <div className="diag-clean">
                      <CircleCheck size={15} />
                      <span>No findings</span>
                      <span className="play-hint">
                        Checked {outcomes.length} {outcomes.length === 1 ? "rule" : "rules"} across {Object.keys(files).length} {Object.keys(files).length === 1 ? "file" : "files"}
                      </span>
                    </div>
                  ) : (
                    <div className="diag-list">
                      {allErrors.map(entry => (
                        <div className="diag-alert" role="alert" key={"err-" + entry.ruleId}>
                          <CircleAlert size={15} />
                          <span className="diag-rule">{entry.ruleId}</span>
                          <span className="diag-msg">{entry.error}</span>
                        </div>
                      ))}
                      {orderedIssues.map(({ ruleId, issue }, i) => {
                        const line = issue.range?.start?.line;
                        const loc = issue.path + (typeof line === "number" && Number.isInteger(line) ? ":" + (line + 1) : "");
                        const inActive = issue.path === activeFile;
                        return (
                          <div className={"diag-item" + (inActive ? " current" : "")} key={ruleId + "-" + i}>
                            <CircleAlert size={15} />
                            <span className="diag-rule">{ruleId}</span>
                            {Object.hasOwn(files, issue.path) ? (
                              <button type="button" className="diag-loc" onClick={() => { jumpToIssue(issue); setDiagOpen(false); }}>
                                {loc}
                              </button>
                            ) : (
                              <span className="diag-loc-static">{loc || "workspace"}</span>
                            )}
                            <span className="diag-msg">{issue.message}</span>
                          </div>
                        );
                      })}
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>
          <div className="head-actions">
            <button className="icon" aria-label="Rename file" title="Rename file" disabled={running}
              onClick={() => setEditFile("rename")}>
              <Pencil size={14} />
            </button>
            <button className="icon" aria-label="Delete file" title="Delete file"
              disabled={running || Object.keys(files).length === 1}
              onClick={() => {
                if (!confirm("Delete " + activeFile + " from this playground?")) return;
                const next = { ...files };
                delete next[activeFile];
                setFiles(next);
                setActiveFile(Object.keys(next)[0]);
                setJumpLine(undefined);
                clearResults();
                setMessage("File deleted");
              }}>
              <Trash2 size={15} />
            </button>
          </div>
        </div>
        <div className="monaco-wrap">
          <CodeEditor
            path={activeFile}
            value={files[activeFile] ?? ""}
            onChange={text => {
              clearResults();
              setFiles(prev => ({ ...prev, [activeFile]: text }));
            }}
            readOnly={running}
            line={jumpLine}
            markers={activeFileMarkers}
            label="File contents"
          />
        </div>
      </section>

      <section className="config-pane" aria-label="Rule configuration">
        <div className="rule-summary">
          <div className="rule-summary-head">
            <RuleIcon id={activeRule.id} />
            <div>
              <h2>{activeRule.id}</h2>
              <p>{activeRule.description}</p>
            </div>
          </div>
          <div className="rule-summary-actions">
            <button type="button" className="secondary" disabled={downloading} onClick={() => download(activeRule)}>
              <Download size={15} /> Download WASM
            </button>
            <button type="button" className="link" disabled={running}
              onClick={() => updateOptions(activeRule, "{}")}>
              Use defaults
            </button>
          </div>
        </div>

        <div className="pane-head">
          <div className="head-left"><strong>Settings · JSON Schema</strong></div>
        </div>
        <div className="schema-scroll">
          <SchemaForm
            rule={activeRule}
            value={activeOptions}
            onChange={json => updateOptions(activeRule, json)}
            disabled={running}
          />
        </div>

        <div className="json-section">
          <div className="pane-head">
            <div className="head-left"><strong>Options · JSON</strong></div>
            <span className={"json-badge " + (optionsValid ? "valid" : "invalid")}>
              {optionsValid ? "Valid" : "Invalid JSON"}
            </span>
          </div>
          <div className="monaco-wrap json-wrap">
            <CodeEditor
              path={activeRule.id + ".options.json"}
              value={activeOptions}
              onChange={json => updateOptions(activeRule, json)}
              readOnly={running}
              label="Rule options"
            />
          </div>
        </div>

        <details className="schema-raw">
          <summary>Options schema</summary>
          <pre>{JSON.stringify(activeRule.schema, null, 2)}</pre>
        </details>
      </section>
    </div>

    {storageWarning && <p className="storage-note">Browser storage is unavailable. Rule selection and options won’t be saved.</p>}

    {editFile && <FileEditor files={files} original={editFile === "rename" ? activeFile : ""}
      close={() => setEditFile(null)}
      save={(next, name) => {
        setFiles(next);
        setActiveFile(name);
        setJumpLine(undefined);
        clearResults();
        setMessage(editFile === "rename" ? "File renamed" : "File added");
        setEditFile(null);
      }} />}

    {installing && <RuleInstaller
      source={source}
      available={availableToInstall}
      close={() => setInstalling(false)}
      installed={handleInstalled}
    />}

    <Status message={running ? "Running WebAssembly…" : message} />
  </div>;
}

function FileEditor({ files, original, close, save }: {
  files: Files; original: string; close: () => void; save: (files: Files, name: string) => void;
}) {
  const [name, setName] = useState(original);
  const [error, setError] = useState("");
  return <Dialog title={original ? "Rename file" : "Add file"} close={close}>
    <form onSubmit={e => {
      e.preventDefault();
      const path = name.trim();
      if (path.includes("\\") || path.split("/").some(part => !part || part === "." || part === ".."))
        return setError("Use a relative file path.");
      const next = { ...files };
      if (original) delete next[original];
      if (Object.keys(next).some(p => p === path || p.startsWith(path + "/") || path.startsWith(p + "/")))
        return setError("That path is already in use.");
      save({ ...next, [path]: original ? files[original] : "" }, path);
    }}>
      <div className="body">
        <label>File path
          <input placeholder="src/main.ts" required value={name} onChange={e => setName(e.target.value)} />
        </label>
        {error && <p role="alert">{error}</p>}
      </div>
      <div className="actions">
        <button className="secondary" type="button" onClick={close}>Cancel</button>
        <button className="primary">{original ? "Rename" : "Add file"}</button>
      </div>
    </form>
  </Dialog>;
}
