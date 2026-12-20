"use client";

import { usePathname } from "next/navigation";
import { ArrowUpRight } from "lucide-react";
import { repo } from "../lib/registry";

export default function Header() {
  const path = usePathname();
  return <header className={path === "/" ? "nav home-nav" : "nav"}>
    <div className="wrap">
      <a className="brand" href="/"><img src="/mark.svg" alt="" width="34" height="34" />FlowcyLint</a>
      <nav aria-label="Main">
        <a href="/registry" aria-current={path === "/registry" || path === "/registry/" ? "page" : undefined}>Registry</a>
        <a href="/playground" aria-current={path === "/playground" || path === "/playground/" ? "page" : undefined}>Playground</a>
        <a className="docs" href={repo + "/blob/main/docs/plugins.md"} target="_blank" rel="noreferrer">Docs <ArrowUpRight size={14} /></a>
      </nav>
      <a href={repo} target="_blank" rel="noreferrer" aria-label="GitHub repository" className="github">
        <svg viewBox="0 0 24 24" width="19" height="19" aria-hidden="true"><path fill="currentColor" d="M12 .6a11.7 11.7 0 0 0-3.7 22.8c.59.1.8-.26.8-.57v-2.19c-3.27.71-3.96-1.38-3.96-1.38-.53-1.37-1.3-1.72-1.3-1.72-1.07-.73.08-.72.08-.72 1.18.08 1.8 1.21 1.8 1.21 1.05 1.8 2.75 1.28 3.42.98.1-.76.41-1.28.75-1.57-2.61-.3-5.35-1.31-5.35-5.81 0-1.28.46-2.33 1.21-3.15-.12-.29-.53-1.49.11-3.1 0 0 .99-.32 3.22 1.2a11.2 11.2 0 0 1 5.86 0c2.24-1.52 3.22-1.2 3.22-1.2.65 1.61.24 2.81.12 3.1.75.82 1.2 1.87 1.2 3.15 0 4.51-2.74 5.51-5.36 5.8.42.36.8 1.08.8 2.18v3.22c0 .31.21.68.81.56A11.7 11.7 0 0 0 12 .6Z" /></svg>
      <span>GitHub</span></a>
    </div>
  </header>;
}
