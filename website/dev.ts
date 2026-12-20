// Use the same API handler under Next's live-reloading development server.
import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import next from "next";
import { api } from "./worker";

const hostname = "127.0.0.1";
const port = Number(process.env.PORT || 3000);
const origin = "http://" + hostname + ":" + port;
const app = next({ dev: true, hostname, port });
const handle = app.getRequestHandler();

app.prepare().then(() => {
  createServer(async (req, res) => {
    if (!req.url?.startsWith("/api/")) return handle(req, res);
    try {
      const response = await api(new Request(origin + req.url, { method: req.method }),
        async () => JSON.parse(await readFile("public/registry/index.json", "utf8")));
      res.writeHead(response.status, Object.fromEntries(response.headers));
      res.end(Buffer.from(await response.arrayBuffer()));
    } catch {
      res.writeHead(500).end();
    }
  }).listen(port, hostname, () => console.log("FlowcyLint on " + origin));
});
