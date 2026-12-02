---
name: reearth-cms-integration-api
description: Write server-side code that creates, updates, publishes, or deletes Re:Earth CMS content with the Integration API and an integration token — imports, sync jobs, publishing scripts, asset uploads. Use whenever the user wants a script or backend that changes Re:Earth CMS data, uploads files as Re:Earth CMS assets, publishes or unpublishes items, reads drafts, or mentions the Re:Earth CMS Integration API or an integration token. Do not use for browser pages that only read published data or submit forms (use reearth-cms-public-api), for receiving Re:Earth CMS webhooks (use reearth-cms-webhook), for operating the CMS from the terminal with the `reearth` CLI, or for Re:Earth Visualizer plugins.
---

# Re:Earth CMS Integration API

The Integration API reads and changes everything in a workspace, drafts included, using an integration token. It runs on a server or in a script, never in a browser.

## Docs

Base: `https://docs.reearth.io/en/developer/cms/` (Japanese: replace `/en/` with `/ja/`)

| Topic | Page |
| --- | --- |
| What the Integration API is for | `overview/integration-api/` |
| Creating an integration and its token | `getting-started/integration-setup/` |
| First request | `getting-started/integration-api-quickstart/` |
| Publishing items | `guides/publish-items/` |
| Uploading files as assets | `guides/upload-assets/` |
| Filtering and sorting items | `guides/filter-items/` |
| Every endpoint and parameter | `integration-api-reference/` |

Use only endpoints and parameters from the reference. Some guides show the token inside browser `<script>` code; do not copy that part.

## The token

- Read it from the environment (`process.env.REEARTH_CMS_TOKEN` or similar). Never write it into code, a page, or a build output.
- Never print it, and never `cat`/`echo` the `.env` file. Keep it out of logs and error messages.
- Never open `.env` itself. Take the variable names from `.env.example` (names, empty values). If there is none, ask the user; only in a non-interactive run, list the names alone with `grep -o '^[^=]*' .env`. Use the names exactly; do not invent others.
- Add a `.env.example` listing the variables your script reads. Node 20.6+ loads the real file with `node --env-file=.env script.mjs`.
- It can create, change, and delete content across the workspace. Suggest a separate integration, connected to a test workspace, for development.
- If a browser feature needs the Integration API, the browser calls your server and the server calls the CMS.

## URLs

Every path starts with the workspace:

```
https://api.cms.reearth.io/api/{workspace}/projects/{project}/models/{model}/items
```

`/api/projects/...` without the workspace returns 404. `{workspace}` and `{project}` take an ID or alias, `{model}` an ID or key. Send `Authorization: Bearer <token>`.

## Check the model's fields first

`GET /api/{workspace}/projects/{project}/models/{model}` returns `schema.fields`, each with `key` and `type`. Use those keys exactly. **A field key that does not exist is silently ignored**: the item is created without it and no error is returned. After writing code that creates items, read one back and check every field is there.

## Creating items

`fields` is an array of `{key, value}` (`type` is optional):

```js
const BASE = `https://api.cms.reearth.io/api/${WS}/projects/${PROJECT}`;
const auth = { Authorization: `Bearer ${process.env.REEARTH_CMS_TOKEN}` };

// 1. Upload a file as an asset (multipart, field name "file").
const form = new FormData();
form.append("file", new Blob([await fs.readFile(photoPath)]), path.basename(photoPath));
const asset = await (await fetch(`${BASE}/assets`, { method: "POST", headers: auth, body: form })).json();

// 2. Create the item. An asset field takes the asset ID.
const res = await fetch(`${BASE}/models/${MODEL}/items`, {
  method: "POST",
  headers: { ...auth, "Content-Type": "application/json" },
  body: JSON.stringify({ fields: [
    { key: "name", value: name },
    { key: "location", value: { type: "Point", coordinates: [lng, lat] } },
    { key: "photo", value: asset.id },
  ] }),
});
if (!res.ok) throw new Error(`Re:Earth CMS ${res.status}: ${await res.text()}`);
const item = await res.json(); // item.id
```

After creating an item, read it back (`GET .../items/{itemId}`): every field you sent must be there. Run the script before finishing; see "Run the script yourself" below for content you should not change yet.

- Success is `200` for items and assets (`201` for a new project).
- A geometry field takes a GeoJSON geometry, `[lng, lat]` order. Reading it back through this API gives a JSON **string**; `JSON.parse` it. (The Public API returns an object.)
- New items are **Drafts**.

## Drafts and publishing

- An item is published when its `refs` contains `"public"`; a draft has only `["latest"]`. Items have no `status` field.
- Publish: `POST .../models/{model}/items/{itemId}/publish`. Unpublish: `.../unpublish`. One item per call; there is no bulk publish endpoint.
- Only published items appear in the Public API.

```js
for (let page = 1; ; page++) {
  const data = await (await fetch(`${BASE}/models/${MODEL}/items?page=${page}&perPage=100`, { headers: auth })).json();
  const items = data.items ?? []; // an empty model returns "items": null
  for (const it of items) {
    if (it.refs?.includes("public")) continue;
    const r = await fetch(`${BASE}/models/${MODEL}/items/${it.id}/publish`, { method: "POST", headers: auth });
    if (!r.ok) console.error(`publish ${it.id}: ${r.status}`);
  }
  if (page * 100 >= data.totalCount) break;
}
```

**Run the script yourself before finishing.** A script that changes content (imports, publishing, deletes) should have a `--dry-run` mode that makes the same reads (schema, item list) and prints what it would change without changing it. Run that, check it finds what you expect, and tell the user the exact command for the real run. If the user asked you to make the change now, run it for real and check the result through the Public API (`https://api.cms.reearth.io/api/p/{workspace}/{project}/{model}`).

## Listing

- `page` and `perPage` (at most 100). The response has `items`, `page`, `perPage`, `totalCount`.
- `items` is `null`, not `[]`, when there are no items.

## Before handing code to the user

- Every path includes the workspace.
- Token read from the environment; never printed, logged, or sent to a browser.
- Field keys match the model's schema; geometry under the geometry field's key; assets uploaded first and linked by ID.
- Drafts found through `refs`; publishing one item per call.
- `items ?? []` when listing.
- Variable names taken from `.env.example` (or the user), not guessed; a `.env.example` for the script's variables.
- Run before handing over: a `--dry-run` for scripts that change content, or the real run if the user asked for the change now, with the result read back.
