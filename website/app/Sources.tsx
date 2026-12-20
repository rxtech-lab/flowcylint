import { useState } from "react";
import { CheckCircle2, ChevronRight, Plus, Server } from "lucide-react";
import { official, registryBase, validID, validRelease, type Source } from "../lib/registry";
import { Dialog } from "./common";

const key = "flowcylint.sources.v1";
type Custom = Exclude<Source, { location: "official" }>;

function validate(source: Custom) {
  if (!validID.test(source.name) || source.name === official.name)
    throw new Error("Choose a unique name with letters, numbers, dots, dashes or underscores.");
  if (source.location === "registry") registryBase(source.url);
  else if (source.location !== "release" || !validRelease.test(source.repo))
    throw new Error("Enter the repository and release tag, for example rxtech-lab/flowcylint:v1.0.0.");
}

export function loadSources() {
  try {
    const saved = JSON.parse(localStorage.getItem(key) || "{}");
    const sources: Source[] = [official];
    for (const custom of saved.custom ?? []) {
      validate(custom);
      sources.push(custom);
    }
    return { sources, active: sources.find(s => s.name === saved.active) ?? official };
  } catch {
    return { sources: [official], active: official };
  }
}

export function saveSources(sources: Source[], active: Source) {
  try {
    localStorage.setItem(key, JSON.stringify({ active: active.name, custom: sources.slice(1) }));
    return true;
  } catch { return false; }
}

export function SourceManager({ sources, source, select, close }: {
  sources: Source[]; source: Source; select: (source: Source, sources: Source[], message: string) => void; close: () => void;
}) {
  const [draft, setDraft] = useState<Custom | null>(null);
  const [original, setOriginal] = useState("");
  const [error, setError] = useState("");
  function edit(item: Custom, original = "") {
    setError("");
    setOriginal(original);
    setDraft(item);
  }

  if (draft) return <Dialog title={original ? "Edit source" : "Add source"} close={() => setDraft(null)}>
    <form onSubmit={event => {
      event.preventDefault();
      try {
        validate(draft);
        const others = sources.filter(s => s.name !== original);
        if (others.some(s => s.name === draft.name)) throw new Error("That name is already in use.");
        select(draft, [...others, draft], "Source saved");
      } catch (e) {
        setError((e as Error).message);
      }
    }}>
      <div className="body">
        <label>Name<input required value={draft.name} onChange={e => setDraft({ ...draft, name: e.target.value })} placeholder="team" /></label>
        <label>Fetcher<select value={draft.location} onChange={e => setDraft(e.target.value === "registry"
          ? { name: draft.name, location: "registry", url: "" }
          : { name: draft.name, location: "release", repo: "" })}>
          <option value="registry">Custom registry</option><option value="release">GitHub release</option>
        </select></label>
        {draft.location === "registry"
          ? <label>Registry URL<input type="url" required placeholder="https://lint.example.org" value={draft.url}
              onChange={e => setDraft({ ...draft, url: e.target.value.trim() })} /></label>
          : <label>Repository and tag<input required placeholder="rxtech-lab/flowcylint:v1.0.0" value={draft.repo}
              onChange={e => setDraft({ ...draft, repo: e.target.value.trim() })} /></label>}
        <p>{draft.location === "registry" ? "Enter a registry base URL with cross-origin access enabled." :
          "Public GitHub releases must include flowcylint-registry.json and a WASM file per rule."}</p>
        {error && <p role="alert">{error}</p>}
      </div>
      <div className="actions">
        {original && <button type="button" className="danger" onClick={() => {
          if (confirm("Remove " + original + " from this browser?"))
            select(source.name === original ? official : source, sources.filter(s => s.name !== original), "Source removed");
        }}>Remove</button>}
        <button className="secondary" type="button" onClick={() => setDraft(null)}>Cancel</button>
        <button className="primary">Save and use</button>
      </div>
    </form>
  </Dialog>;

  return <Dialog title="Rule sources" close={close}>
    <div className="body">
      <p>Choose where to find rules. Your sources and selection stay in this browser.</p>
      {sources.map(s => <div className="source row" key={s.name}>
        <button onClick={() => select(s, sources, "Source selected")}>
          {s.name === source.name ? <CheckCircle2 className="accent" size={19} /> : <Server size={19} />}
          <span>{s.location === "official" ? "Official registry" : s.name}
            <small>{s.location === "official" ? "FlowcyLint" : s.location === "registry" ? s.url : s.repo}</small>
          </span>
        </button>
        {s.location !== "official" && <button className="link" onClick={() => edit(s, s.name)}>Edit <ChevronRight size={15} /></button>}
      </div>)}
    </div>
    <div className="actions"><button className="primary" onClick={() => edit({ name: "", location: "registry", url: "" })}><Plus size={16} /> Add source</button></div>
  </Dialog>;
}
