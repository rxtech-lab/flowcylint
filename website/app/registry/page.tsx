import Registry from "../Registry";

export const metadata = {
  title: "Rule registry · FlowcyLint",
  description: "Search, try and download WebAssembly lint rules from FlowcyLint and your own registries.",
};

export default function RegistryPage() {
  return <Registry />;
}
