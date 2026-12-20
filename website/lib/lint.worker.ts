import { execute, type Workspace } from "./execute";

type Job = { host: ArrayBuffer; plugin: ArrayBuffer; workspace: Workspace };

self.onmessage = async ({ data }: MessageEvent<Job>) => {
  try {
    const { host, plugin, workspace } = data;
    self.postMessage({ report: await execute(host, plugin, workspace) });
  } catch (error) {
    self.postMessage({ error: (error as Error).message });
  }
};
