import { readFileSync } from "node:fs";
import { request as httpRequest } from "node:http";
import { createServer } from "node:https";

const [site, web, keyPath, certPath] = process.argv.slice(2);
const origin = new URL(site);
const upstream = new URL(web);
if (origin.origin !== site || upstream.origin !== web || origin.protocol !== "https:" ||
    upstream.protocol !== "http:" || !origin.port ||
    [origin, upstream].some(url => url.hostname !== "127.0.0.1" || url.username || url.password)) {
  throw new Error("Expected loopback HTTPS and HTTP origins");
}

const tls = { key: readFileSync(keyPath), cert: readFileSync(certPath) };
createServer(tls, (request, response) => {
  const outgoing = httpRequest({
    hostname: upstream.hostname,
    port: upstream.port,
    method: request.method,
    path: request.url,
    headers: {
      ...request.headers,
      host: origin.host,
      "x-forwarded-host": origin.host,
      "x-forwarded-proto": "https",
    },
  }, incoming => {
    response.writeHead(incoming.statusCode, incoming.headers);
    incoming.pipe(response);
  });
  outgoing.on("error", () => {
    if (response.headersSent) response.destroy();
    else response.writeHead(502).end();
  });
  response.on("close", () => outgoing.destroy());
  request.pipe(outgoing);
}).listen(Number(origin.port), origin.hostname);
