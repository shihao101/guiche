import { createServer, request as httpRequest } from "node:http";

const port = Number(process.env.GQ_E2E_ACTIVITY_PROXY_PORT ?? 11435);
const state = {
  first_disconnect_done: false,
  first_event_id: "",
  reconnect_last_event_id: "",
  reconnect_last_event_ids: [],
  reconnect_count: 0,
  reconnect_pending: false
};

function replyJSON(response, status, payload) {
  response.writeHead(status, { "content-type": "application/json", "cache-control": "no-store" });
  response.end(JSON.stringify(payload));
}

function proxyRequest(request, response, disconnectOnFirstEvent) {
  const upstream = httpRequest({ hostname: "127.0.0.1", port: 8080, path: request.url, method: request.method, headers: { ...request.headers, host: "127.0.0.1:8080" } }, (upstreamResponse) => {
    const headers = { ...upstreamResponse.headers };
    delete headers["content-length"];
    response.writeHead(upstreamResponse.statusCode ?? 502, headers);
    if (!disconnectOnFirstEvent) { upstreamResponse.pipe(response); return; }

    let pending = "";
    upstreamResponse.on("data", (chunk) => {
      pending += chunk.toString("utf8");
      while (true) {
        const separator = pending.match(/\r?\n\r?\n/);
        if (!separator || separator.index === undefined) break;
        const frameEnd = separator.index + separator[0].length;
        const block = pending.slice(0, separator.index);
        const frame = pending.slice(0, frameEnd);
        pending = pending.slice(frameEnd);
        const idLine = block.split(/\r?\n/).find((line) => line.startsWith("id:"));
        if (!idLine) continue;
        // Forward exactly one complete SSE frame; never leak later frames from the same TCP chunk.
        response.write(frame);
        state.first_event_id = idLine.slice(3).trim();
        state.first_disconnect_done = true;
        upstreamResponse.destroy();
        response.end();
        return;
      }
    });
    upstreamResponse.on("end", () => { if (!response.writableEnded) response.end(); });
    upstreamResponse.on("error", () => { if (!response.writableEnded) response.end(); });
  });
  upstream.on("error", (error) => {
    if (!response.headersSent) response.writeHead(502, { "content-type": "text/plain" });
    if (!response.writableEnded) response.end("Activity fault proxy upstream error: " + String(error));
  });
  request.pipe(upstream);
}

const server = createServer((request, response) => {
  if (request.url === "/__test/state" && request.method === "GET") return replyJSON(response, 200, state);
  if (request.url === "/__test/reset" && request.method === "POST") {
    state.first_disconnect_done = false;
    state.first_event_id = "";
    state.reconnect_last_event_id = "";
    state.reconnect_last_event_ids = [];
    state.reconnect_count = 0;
    state.reconnect_pending = false;
    return replyJSON(response, 200, { reset: true });
  }
  const isStream = request.url?.includes("/events/stream") ?? false;
  const lastEventID = String(request.headers["last-event-id"] ?? "");
  if (isStream && lastEventID) {
    if (!state.reconnect_last_event_id) state.reconnect_last_event_id = lastEventID;
    state.reconnect_last_event_ids.push(lastEventID);
    state.reconnect_count += 1;
    state.reconnect_pending = true;
    setTimeout(() => { state.reconnect_pending = false; proxyRequest(request, response, false); }, 3000);
    return;
  }
  proxyRequest(request, response, isStream && !state.first_disconnect_done);
});

server.listen(port, "127.0.0.1", () => {
  process.stdout.write("Guiche Activity SSE fault proxy listening on 127.0.0.1:" + port + "\n");
});
