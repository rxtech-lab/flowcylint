"use client";

import { useState } from "react";
import { Pause, Play } from "lucide-react";

export default function HeroVisual() {
  const [paused, setPaused] = useState(false);

  return <div className="flight" data-paused={paused}>
    <div className="sky" aria-hidden="true">
      <svg viewBox="0 0 600 400" fill="none">
        <g className="wind" stroke="white" strokeLinecap="round" strokeWidth="3">
          <path d="M-15 136l110 -16m-38 34 73 -10M389 63l94 -15m-52 28 103 -16M445 325l130 15m-62 -18 136 14" />
        </g>
        <path className="spark" d="M82 27Q85 46 99 48Q85 50 82 69Q80 50 65 48Q80 46 82 27Z" />
        <path className="spark" d="M107 57Q109 67 116 68Q109 69 107 79Q105 69 98 68Q105 67 107 57Z" />
        <path className="spark" d="M520 335Q521 349 532 350Q521 351 520 365Q518 351 507 350Q518 349 520 335Z" />
      </svg>
      <img src="/pilot.webp" width="1536" height="1024" alt="" fetchPriority="high" />
    </div>
    <button className="motion" type="button" aria-label={paused ? "Play animation" : "Pause animation"}
      onClick={() => setPaused(!paused)}>
      {paused ? <Play size={15} fill="currentColor" /> : <Pause size={15} fill="currentColor" />}
    </button>
  </div>;
}
