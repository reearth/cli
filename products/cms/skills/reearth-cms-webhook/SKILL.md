---
name: reearth-cms-webhook
description: Write a server that receives Re:Earth CMS webhooks — verifying the Reearth-Signature header, reading the event payload, and reacting to item or asset events (notify Slack or email, rebuild a site, purge a cache, sync another system). Use whenever the user wants something to happen automatically when Re:Earth CMS content is created, updated, published, unpublished, or deleted, or mentions Re:Earth CMS webhooks, the Reearth-Signature header, or a webhook secret, or reports "invalid signature" errors from Re:Earth CMS. Do not use for code that reads or posts content through the Public API (use reearth-cms-public-api), for scripts that change content with an integration token (use reearth-cms-integration-api), for webhooks from other services such as Stripe or GitHub, or for Re:Earth Visualizer plugins.
---

# Re:Earth CMS webhooks

When a selected event happens, the CMS sends an HTTP `POST` with a JSON body to your URL, signed with a secret the user chose. Your server checks the signature, answers quickly, and does its work.

## Docs

Base: `https://docs.reearth.io/en/developer/cms/` (Japanese: replace `/en/` with `/ja/`)

| Topic | Page |
| --- | --- |
| What webhooks are | `overview/webhook/` |
| Setup in the CMS, event list | `getting-started/webhook-quickstart/` |

The docs do not describe the signature format or the payload. Use the sections below for those; they match real deliveries.

## Setup the user does in the CMS

A webhook belongs to an integration the user owns. In the CMS: **My Integrations** → open the integration → **Webhook** tab → **New Webhook**, then fill in:

- **Name**: any label.
- **URL**: your endpoint. It must be reachable from the internet; for local testing use a tunnel (e.g. ngrok, cloudflared).
- **Secret**: any string. Your server needs the same value, from an environment variable such as `CMS_WEBHOOK_SECRET`. Never put the secret in the code.
- **Trigger Event**: Item (Create, Update, Delete, Publish, Unpublish) and Asset (Upload, Decompress, Delete).

Click **Save**, then switch the webhook **ON** on its card.

Tell the user these steps; you cannot do them through an API.

## The request

- Header `Reearth-Signature: v1,t=<unix seconds>,<hex>`
- **No `Content-Type` header.** Body parsers that wait for `application/json` (`express.json()`, many framework defaults) leave the body empty, and the signature check then fails on every request.
- Body (item events):

```json
{
  "id": "<event id>",
  "type": "item.publish",
  "timestamp": "2026-12-01T02:33:57.895Z",
  "data": {
    "item": { "id": "...", "modelId": "...", "fields": [{ "id": "...", "key": "name", "type": "text", "value": "Central Park" }], "createdAt": "...", "updatedAt": "..." },
    "model": { "id": "...", "key": "parks", "name": "Parks", "projectId": "...", "schemaId": "..." },
    "schema": { "id": "...", "projectId": "...", "fields": [...] }
  },
  "operator": { "integration": { "id": "..." } }
}
```

- `type` is `item.create`, `item.publish`, `item.unpublish`, and so on. It is the only thing that says what happened: the item has no published/draft status.
- `fields` is an array of `{id, key, type, value}`. A geometry field's `value` is a JSON **string**, e.g. `"{\"coordinates\":[139.75,35.7],\"type\":\"Point\"}"`; `JSON.parse` it.
- For an event type you have not handled before, log one real delivery and check its shape before relying on it.

## Verifying the signature

The hex is HMAC-SHA256 with the secret as key, over `v1:<t>:` followed by the **raw body bytes**. Verify the bytes as received: re-serializing parsed JSON changes them.

```js
import { createServer } from "node:http";
import { createHmac, timingSafeEqual } from "node:crypto";

const SECRET = process.env.CMS_WEBHOOK_SECRET;
const MAX_AGE = 300; // seconds; rejects replayed requests

function verify(header, raw) {
  const m = /^v1,t=(\d+),([0-9a-f]{64})$/.exec(header ?? "");
  if (!m) return false;
  if (Math.abs(Date.now() / 1000 - Number(m[1])) > MAX_AGE) return false;
  const expected = createHmac("sha256", SECRET).update(`v1:${m[1]}:`).update(raw).digest();
  return timingSafeEqual(Buffer.from(m[2], "hex"), expected);
}

createServer((req, res) => {
  if (req.method !== "POST" || req.url !== "/webhook") return res.writeHead(404).end();
  const chunks = [];
  req.on("data", (c) => chunks.push(c));
  req.on("end", () => {
    const raw = Buffer.concat(chunks);
    if (!verify(req.headers["reearth-signature"], raw)) return res.writeHead(401).end();
    const event = JSON.parse(raw);
    res.writeHead(200).end();          // answer first...
    handle(event).catch(console.error); // ...then do the slow work
  });
}).listen(process.env.PORT ?? 8080);
```

With Express, use `express.raw({ type: "*/*" })` on the webhook route so `req.body` is the raw `Buffer` whatever the headers say. Do not use `express.json()` there.

Before you finish, run the server and send it one correctly signed request and one with a wrong signature, without a `Content-Type` (in Node, `fetch` with a `Buffer` body sends none). Check 200 and 401.

## Things that surprise people

- **Answer fast.** Reply 2xx right after verifying, and do slow work (Slack, email, rebuilds) afterwards or in a queue. A slow reply counts as a failure and the CMS sends the event again.
- **The same event can arrive more than once, and late.** Use the event `id` to skip duplicates, and do not assume events arrive in order.
- **A webhook receives events from every project in the workspace.** Filter on `data.model.projectId` (and `data.model.key`) if the server is meant for one project.
- Never log the secret or the signature header with the secret nearby.

## Before handing code to the user

- Signature checked over the raw body, `v1:<t>:` prefix included, with a constant-time compare.
- Works with no `Content-Type` (no JSON-only body parser on the route).
- Bad signature → 401, and nothing is done.
- Replies 2xx before slow work; duplicates skipped by event `id`.
- Acts only on the event types the user asked for; filters by project if needed.
- Secret read from the environment. The user is told the CMS setup steps above.
- Tested with a signed and a wrongly signed request.
