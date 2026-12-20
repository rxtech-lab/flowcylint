import worker from "../../worker";

// Share the registry API with the custom-domain Worker.
export function onRequest({ request, env }: { request: Request; env: Parameters<typeof worker.fetch>[1] }) {
  return worker.fetch(request, env);
}
