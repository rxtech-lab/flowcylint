import { useEffect, useRef, useState } from "react";
import { Download } from "lucide-react";
import { installModule } from "../../lib/playground";
import type { Rule, Source } from "../../lib/registry";
import { Dialog, RuleIcon, Status } from "../common";

export default function RuleInstaller({ source, available, close, installed }: {
  source: Source; available: Rule[]; close: () => void; installed: (rule: Rule) => void;
}) {
  const [pending, setPending] = useState("");
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const job = useRef<AbortController | null>(null);
  useEffect(() => () => job.current?.abort(), []);

  async function install(rule: Rule) {
    const controller = new AbortController();
    job.current = controller;
    setError("");
    setPending(rule.id);
    try {
      await installModule(source, rule, controller.signal);
      if (!controller.signal.aborted) installed(rule);
    } catch (error) {
      if (controller.signal.aborted) return;
      setError((error as Error).message);
      setPending("");
    }
  }

  const matches = available.filter(rule => (rule.id + " " + rule.description).toLowerCase().includes(query.trim().toLowerCase()));
  return <Dialog title="Install rule" close={close}>
    <div className="body">
      <p>Choose a browser-compatible rule from {source.location === "official" ? "the official registry" : source.name}.</p>
      {available.length > 6 && <input type="search" aria-label="Search available rules" placeholder="Search rules"
        value={query} onChange={e => setQuery(e.target.value)} />}
      {error && <p role="alert">{error}</p>}
      {!matches.length && <p>No matching rules</p>}
      {matches.map(rule => <div className="install-item row" key={rule.id}>
        <RuleIcon id={rule.id} />
        <div><h3>{rule.id}</h3><p>{rule.description}</p></div>
        <button className="secondary" aria-label={"Install " + rule.id} disabled={!!pending} onClick={() => install(rule)}>
          <Download size={15} /> Install
        </button>
      </div>)}
    </div>
    <Status message={pending ? "Installing " + pending + "…" : ""} />
  </Dialog>;
}
