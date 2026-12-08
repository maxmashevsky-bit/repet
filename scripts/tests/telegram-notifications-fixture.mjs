import http from "node:http";
import { readFile } from "node:fs/promises";
import { setTimeout } from "node:timers/promises";

const token = (await readFile(process.env.LEARNING_TELEGRAM_BOT_TOKEN_FILE, "utf8")).trim();
const botPath = `/bot${token}/`;
const username = process.env.LEARNING_TELEGRAM_BOT_USERNAME || "RepetLearningFixtureBot";
const updates = [];
const messages = [];
const attempts = [];
const faults = new Map();
const files = new Map();
const callbacks = [];

function reply(response, status, data) {
  response.writeHead(status, { "Content-Type": "application/json" });
  response.end(JSON.stringify(data));
}

async function readJSON(request) {
  let body = "";
  for await (const chunk of request) {
    body += chunk;
    if (body.length > 704 * 1024) throw new Error("Fixture request too large");
  }
  return JSON.parse(body);
}

http.createServer(async (request, response) => {
  try {
    if (request.method === "GET" && request.url === "/state") {
      reply(response, 200, { messages, attempts, callbacks });
      return;
    }
    const fileURL = `/file${botPath}`;
    if (request.method === "GET" && request.url?.startsWith(fileURL)) {
      const file = files.get(request.url.slice(fileURL.length));
      if (!file) {
        response.writeHead(404).end();
        return;
      }
      response.writeHead(200, { "Content-Type": "application/octet-stream" }).end(file.data);
      return;
    }
    if (request.method !== "POST") {
      response.writeHead(404).end();
      return;
    }
    const body = await readJSON(request);
    switch (request.url) {
      case "/update":
        updates.push(body);
        reply(response, 200, { ok: true });
        break;
      case "/retry-once":
        faults.set(Number(body.chat_id), body.retry_after);
        reply(response, 200, { ok: true });
        break;
      case "/file": {
        if (!/^[a-zA-Z0-9_-]+$/.test(body.id) || !["png", "jpg"].includes(body.extension)) {
          reply(response, 400, { ok: false });
          break;
        }
        const path = `receipts/${body.id}.${body.extension}`;
        files.set(path, { data: Buffer.from(body.base64, "base64"), failOnce: body.fail_once });
        reply(response, 200, { ok: true });
        break;
      }
      case `${botPath}getMe`:
        reply(response, 200, { ok: true, result: { is_bot: true, username } });
        break;
      case `${botPath}getWebhookInfo`:
        reply(response, 200, { ok: true, result: { url: "" } });
        break;
      case `${botPath}getUpdates`: {
        const offset = body.offset ?? 0;
        while (updates.length && updates[0].update_id < offset) updates.shift();
        if (!updates.length) await setTimeout(250);
        reply(response, 200, { ok: true, result: updates.slice(0, 20) });
        break;
      }
      case `${botPath}answerCallbackQuery`:
        callbacks.push(body);
        reply(response, 200, { ok: true, result: true });
        break;
      case `${botPath}getFile`: {
        const path = [...files.keys()].find(key => key.split("/").at(-1).split(".")[0] === body.file_id);
        const file = files.get(path);
        if (!file || file.failOnce) {
          if (file) file.failOnce = false;
          reply(response, 404, { ok: false });
          break;
        }
        reply(response, 200, { ok: true, result: { file_path: path, file_size: file.data.length } });
        break;
      }
      case `${botPath}sendMessage`: {
        const chatID = Number(body.chat_id);
        const retryAfter = faults.get(chatID);
        const status = retryAfter === undefined ? 200 : 429;
        attempts.push({ chat_id: chatID, status, at: Date.now() });
        if (status === 429) {
          faults.delete(chatID);
          reply(response, status, { ok: false, error_code: 429, parameters: { retry_after: retryAfter } });
          break;
        }
        const messageID = messages.length + 1;
        messages.push({ ...body, message_id: messageID });
        reply(response, status, { ok: true, result: { message_id: messageID } });
        break;
      }
      default:
        response.writeHead(404).end();
    }
  } catch {
    response.writeHead(400).end();
  }
}).listen(Number(process.env.REPET_TELEGRAM_FIXTURE_PORT ?? 18149), "127.0.0.1");
