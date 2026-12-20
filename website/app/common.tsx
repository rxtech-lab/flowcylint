"use client";

import { useEffect, useRef, type ReactNode } from "react";
import {
  AppWindow, Boxes, Braces, CaseSensitive, FileText, FolderClosed, Folders,
  Layers, Network, SquareTerminal, X, type LucideIcon,
} from "lucide-react";
import type { Rule } from "../lib/registry";

const icons = new Map<string, [LucideIcon, string]>([
  ["max-file-lines", [FileText, "blue"]],
  ["max-folder-files", [FolderClosed, "orange"]],
  ["layout", [Folders, "violet"]],
  ["naming", [CaseSensitive, "teal"]],
  ["swiftui-missing-environment", [AppWindow, "pink"]],
  ["native", [SquareTerminal, "indigo"]],
  ["go-structure", [Boxes, "blue"]],
  ["boundaries", [Network, "violet"]],
]);

export function RuleIcon({ id }: { id: string }) {
  const [Icon, color] = icons.get(id) || [id.startsWith("lsp-") ? Braces : Layers, "teal"];
  return <span className={"rule-icon " + color}><Icon size={23} strokeWidth={1.85} /></span>;
}

export function languages(rule: Rule) {
  if (!rule.languages.length || rule.languages.includes("*")) return "All languages";
  return rule.languages.map(x => x === "javascript" ? "JavaScript" : x === "typescript" ? "TypeScript" : x[0]?.toUpperCase() + x.slice(1)).join(", ");
}

export function Dialog({ title, close, children, wide = false }: {
  title: string; close: () => void; children: ReactNode; wide?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const dialog = ref.current!;
    dialog.showModal();
    return () => dialog.close();
  }, []);
  return <dialog ref={ref} aria-label={title} className={wide ? "wide" : ""} onCancel={close}
    onClick={e => { if (e.target === ref.current) close(); }}>
    <div className="sheet">
      <header className="row">
        <h2>{title}</h2>
        <button className="icon" aria-label="Close" onClick={close}><X size={19} /></button>
      </header>
      {children}
    </div>
  </dialog>;
}

export function Status({ message }: { message: string }) {
  return message ? <div className="toast" role="status">{message}</div> : null;
}
