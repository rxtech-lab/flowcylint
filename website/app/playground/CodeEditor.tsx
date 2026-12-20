"use client";

import dynamic from "next/dynamic";

// Monaco reads browser APIs while loading. Keep it out of the static render.
export default dynamic(() => import("./MonacoEditor"), {
  ssr: false,
  loading: () => <div role="status" style={{ padding: 16, color: "var(--muted)" }}>Loading editor…</div>,
});
