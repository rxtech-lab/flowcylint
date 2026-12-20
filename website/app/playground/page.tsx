import { Suspense } from "react";
import RuleLoader from "./RuleLoader";
import "./playground.css";

export const metadata = {
  title: "Playground · FlowcyLint",
  description: "Try FlowcyLint rules on virtual files in your browser.",
};

export default function PlaygroundPage() {
  return <main className="playground">
    <div className="play-intro">
      <h1>Playground</h1>
      <p>Run WebAssembly rules on virtual files in your browser.</p>
    </div>
    <Suspense fallback={<div className="empty" role="status">Loading rules…</div>}>
      <RuleLoader />
    </Suspense>
  </main>;
}
