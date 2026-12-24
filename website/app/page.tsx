import { readFile } from "node:fs/promises";
import { ArrowRight, ArrowUpRight, AppWindow, Blocks, PackageCheck, Play, SquareTerminal } from "lucide-react";
import { repo, type Rule } from "../lib/registry";
import HeroVisual from "./HeroVisual";
import { RulePreview } from "./Registry";
import "./landing.css";

const workflows = [
  {
    Icon: AppWindow,
    title: "Try it in your browser",
    detail: "Edit sample files and see which lines break a rule. No setup required.",
    link: "Try a sample",
    href: "/playground?rule=max-file-lines",
  },
  {
    Icon: SquareTerminal,
    title: "Run it from the CLI",
    detail: "Check your project locally or run the same lint policy in CI.",
    link: "Download the CLI",
    href: repo + "/releases/latest",
  },
  {
    Icon: PackageCheck,
    title: "Install in RxCode",
    detail: "Choose rules from the registry and enable them for one project or all of them.",
    link: "Read the guide",
    href: repo + "/blob/main/docs/plugins.md#install-from-a-source",
  },
];

export default async function Page() {
  const index: Rule[] = JSON.parse(await readFile("public/registry/index.json", "utf8"));
  const source = await readFile("motion/FlowcyLint.jsx", "utf8");
  const featured = index.slice(0, 10);

  return <main className="landing">
    <section className="hero">
      <div className="wrap hero-grid">
        <div className="intro">
          <h1>Your code.<br /><span>Your rules.
            <svg viewBox="0 0 360 20" preserveAspectRatio="none" aria-hidden="true">
              <path fill="currentColor" d="M2 16Q140 -9 342 7Q371 12 344 13Q155 5 11 20Q-3 20 2 16Z" />
            </svg>
          </span></h1>
          <p>Test WebAssembly lint rules in your browser, then run the same checks in RxCode, your terminal, and CI.</p>
          <div className="cta">
            <a className="primary" href="/playground"><Play size={17} fill="currentColor" /> Open playground</a>
            <a className="secondary" href="/registry"><Blocks size={19} /> Browse registry</a>
          </div>
        </div>
        <HeroVisual source={source} />
      </div>
    </section>

    <section className="workflows" aria-label="Ways to use FlowcyLint">
      <div className="wrap">
        {workflows.map(({ Icon, title, detail, link, href }) =>
          <a key={title} href={href}>
            <span className="spot" aria-hidden="true"><Icon size={30} /></span>
            <h2>{title}</h2>
            <p>{detail}</p>
            <span className="workflow-link">{link} {href.startsWith("/") ? <ArrowRight size={16} /> : <ArrowUpRight size={16} />}</span>
          </a>
        )}
      </div>
    </section>

    <section className="wrap preview" id="registry">
      <div className="row preview-head">
        <h2>Featured rules <span className="count">{featured.length}</span></h2>
        <a className="link" href="/registry">View all rules <ArrowRight size={16} /></a>
      </div>
      <RulePreview rules={featured} />
      <footer className="row">
        <a href={repo + "/blob/main/docs/plugins.md"}>Build your own rule <ArrowUpRight size={14} /></a>
        <a href="/api/rules">Registry API <ArrowUpRight size={14} /></a>
      </footer>
    </section>
  </main>;
}
