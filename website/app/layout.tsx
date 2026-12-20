import type { Metadata } from "next";
import { GeistSans } from "geist/font/sans";
import { GeistMono } from "geist/font/mono";
import Header from "./Header";
import "./style.css";
import "./dialog.css";

export const metadata: Metadata = {
  title: "FlowcyLint · WebAssembly lint rules",
  description: "Find, test and download WebAssembly rules for the FlowcyLint CLI and RxCode.",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return <html lang="en" className={GeistSans.variable + " " + GeistMono.variable}>
    <body><Header />{children}</body>
  </html>;
}
