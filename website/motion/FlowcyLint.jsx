import { AbsoluteFill, Composition, registerRoot, useCurrentFrame } from "remotion";

const width = 1080;
const height = 680;
const frames = 240;
const mono = "Menlo, Consolas, monospace";
const ink = "#e2edff";
const pink = "#fc99cd";
const blue = "#82c5ff";
const amber = "#ffcb75";
const mint = "#60ebc2";

function Box({ x, y, w, h, fill, radius = 0, children }) {
  return <div style={{ position: "absolute", left: x, top: y, width: w, height: h,
    backgroundColor: fill, borderRadius: radius }}>{children}</div>;
}

function Line({ number, children }) {
  return <div style={{ position: "absolute", top: 132 + (number - 1) * 76, left: 48,
    display: "flex", gap: 44, fontSize: 40, fontFamily: mono, whiteSpace: "pre", color: ink }}>
    <span style={{ color: "#8095b9" }}>{number}</span>
    <span>{children}</span>
  </div>;
}

function Demo() {
  const frame = useCurrentFrame();
  const progress = (start, end) => Math.min(1, Math.max(0, (frame - start) / (end - start)));
  const ease = t => 1 - (1 - t) ** 3;
  const fix = " - discount";
  const typed = Math.round(fix.length * (progress(90, 132) - progress(216, 235)));
  const warning = frame < 90 || frame >= 235;
  const checking = frame >= 132 && frame < 160;
  const passed = frame >= 160 && frame < 216;
  const accent = warning ? amber : passed ? mint : blue;
  const slide = ease(progress(160, 173));

  return <AbsoluteFill style={{ backgroundColor: "#101d36", fontFamily: "Arial, sans-serif" }}>
    <Box x={0} y={0} w={width} h={92} fill="#1b2b48">
      {["#ff807b", "#ffcf70", "#60ddb0"].map((fill, i) =>
        <Box key={fill} x={44 + i * 40} y={35} w={22} h={22} radius={11} fill={fill} />)}
      <Box x={407} y={24} w={44} h={44} fill="#307fea" radius={7}>
        <div style={{ fontSize: 24, fontWeight: 700, color: "#ffffff", textAlign: "center", lineHeight: 1.85 }}>TS</div>
      </Box>
      <div style={{ position: "absolute", left: 472, top: 26, color: ink, fontSize: 34,
        fontFamily: mono }}>checkout.ts</div>
    </Box>

    {warning && <Box x={0} y={195} w={width} h={76} fill="#352f33">
      <Box x={0} y={0} w={7} h={76} fill={amber} />
      <Box x={308} y={61} w={194} h={4} fill={amber} radius={2} />
    </Box>}
    {checking && <Box x={0} y={102 + 350 * progress(132, 160)} w={width} h={5} fill={blue} />}
    {passed && <Box x={0} y={271} w={width * slide} h={76} fill="#123937" />}

    <Line number={1}><span style={{ color: pink }}>function </span><span style={{ color: blue }}>total</span>(price: <span style={{ color: mint }}>number</span>) {"{"}</Line>
    <Line number={2}>{"  "}<span style={{ color: pink }}>const </span>discount = <span style={{ color: amber }}>5</span>;</Line>
    <Line number={3}>{"  "}<span style={{ color: pink }}>return </span>price<span style={{ color: mint }}>{fix.slice(0, typed)}</span>
      {!checking && !passed && <span style={{ color: frame % 30 < 17 ? blue : "#101d36" }}>▏</span>}
    </Line>
    <Line number={4}>{"}"}</Line>

    <Box x={36} y={480} w={1008} h={158} radius={24}
      fill={warning ? "#352f33" : passed ? "#123937" : "#1b304e"}>
      <Box x={32} y={45} w={68} h={68} radius={34} fill={accent}>
        <div style={{ textAlign: "center", color: "#101d36", fontSize: 46, lineHeight: 1.45, fontWeight: 700 }}>
          {warning ? "!" : passed ? "✓" : "›"}
        </div>
      </Box>
      <div style={{ position: "absolute", left: 132, top: 26, fontFamily: mono, fontSize: 30, color: accent }}>
        {passed ? "FlowcyLint" : "dead-code"}
      </div>
      <div style={{ position: "absolute", left: 132, top: 73 + (passed ? 14 * (1 - slide) : 0),
        fontSize: 42, color: ink, fontWeight: 600 }}>
        {warning ? "Unused variable ‘discount’" : checking ? "Checking checkout.ts…" :
          passed ? "All checks passed" : "Editing checkout.ts"}
      </div>
    </Box>
    <Box x={0} y={height - 6} w={width * frame / (frames - 1)} h={6} fill={accent} />
  </AbsoluteFill>;
}

registerRoot(() => <Composition id="FlowcyLint" component={Demo} width={width} height={height}
  fps={30} durationInFrames={frames} />);
