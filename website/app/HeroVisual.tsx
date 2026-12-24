"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { MotionSwiftPlayer, MotionSwiftProvider, useMotionSwift } from "@motionswift/wasm/react";
import { Pause, Play } from "lucide-react";

export default function HeroVisual({ source }: { source: string }) {
  const files = useMemo(() => ({ "index.jsx": source }), [source]);
  return <MotionSwiftProvider files={files}>
    <Demo />
  </MotionSwiftProvider>;
}

function Demo() {
  const container = useRef<HTMLDivElement>(null);
  const [visible, setVisible] = useState(true);
  const [paused, setPaused] = useState(true);
  const { status, playing, play, pause, renderedFrame } = useMotionSwift();

  useEffect(() => {
    const motion = matchMedia("(prefers-reduced-motion: reduce)");
    const update = () => setPaused(motion.matches);
    update();
    motion.addEventListener("change", update);
    const observer = new IntersectionObserver(([entry]) => setVisible(entry.isIntersecting));
    observer.observe(container.current!);
    return () => {
      observer.disconnect();
      motion.removeEventListener("change", update);
    };
  }, []);

  // The player stops on its final frame. Calling play there starts a new loop.
  useEffect(() => {
    if (status !== "ready") return;
    if (visible && !paused) {
      if (!playing) play();
    } else if (playing) pause();
  }, [visible, paused, status, playing, play, pause]);

  return <div className="demo" ref={container}>
    {status === "error" ?
      <p>FlowcyLint flags an unused discount in checkout.ts. Using it in the total clears the warning.</p> :
      <MotionSwiftPlayer data-frame={renderedFrame} aria-label="FlowcyLint flags an unused discount, then passes after the discount is applied to the total." />}
    {status === "ready" &&
      <button className="motion" type="button" aria-label={paused ? "Play animation" : "Pause animation"}
        onClick={() => setPaused(!paused)}>
        {paused ? <Play size={15} fill="currentColor" /> : <Pause size={15} fill="currentColor" />}
      </button>}
  </div>;
}
