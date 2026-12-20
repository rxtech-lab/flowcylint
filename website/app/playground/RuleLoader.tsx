"use client";

import { useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import { catalog } from "../../lib/download";
import { official, portable, type Rule, type Source } from "../../lib/registry";
import Playground from "../Playground";
import { loadSources } from "../Sources";

export default function RuleLoader() {
  const params = useSearchParams();
  const name = params.get("source") ?? official.name;
  return <Rules key={name} name={name} id={params.get("rule")} />;
}

function Rules({ name, id }: { name: string; id: string | null }) {
  const [data, setData] = useState<{ source: Source; rules: Rule[] }>();
  const [error, setError] = useState("");

  useEffect(() => {
    // Only fetch from a saved source. Links never supply a registry URL.
    const source = loadSources().sources.find(s => s.name === name);
    if (!source) {
      setError("This source isn’t saved in your browser. Add it in the registry first.");
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    catalog(source, signal).then(rules => {
      if (!signal.aborted) setData({ source, rules: rules.filter(portable) });
    }).catch(e => {
      if (!signal.aborted) setError(e.message);
    });
    return () => controller.abort();
  }, [name]);

  if (error) return <Unavailable message={error} />;
  if (!data) return <div className="empty" role="status">Loading rules…</div>;
  const { source, rules } = data;
  const rule = id === null
    ? rules.find(r => r.id === "max-file-lines") ?? rules[0]
    : rules.find(r => r.id === id);
  if (!rule) return <Unavailable message="This rule is missing or can’t run in a browser." />;

  return <Playground key={rule.id} rule={rule} source={source} catalog={rules} requested={id !== null} />;
}

function Unavailable({ message }: { message: string }) {
  return <div className="empty" role="alert">
    <strong>Couldn’t open the playground</strong>
    <span>{message}</span>
    <a className="secondary" href="/registry">Browse rules</a>
  </div>;
}
