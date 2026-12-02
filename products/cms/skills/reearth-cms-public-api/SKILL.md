---
name: reearth-cms-public-api
description: Write code that reads or submits Re:Earth CMS content through the Public API — fetching published items as JSON or GeoJSON for websites, maps and apps, and posting form submissions into a model without a token. Use whenever the user wants to show Re:Earth CMS data on a web page or map, build a form or browser feature that saves into Re:Earth CMS, or mentions the Re:Earth CMS Public API, `api.cms.reearth.io/api/p/`, published items, the Posting tab, or allowed origins. Do not use for server-side scripts that create, update, publish, or upload with an integration token (use reearth-cms-integration-api), for receiving Re:Earth CMS webhooks (use reearth-cms-webhook), for operating the CMS from the terminal with the `reearth` CLI, or for Re:Earth Visualizer plugins.
---

# Re:Earth CMS Public API

The Public API serves a project's published content to anyone, and accepts anonymous submissions into models where posting is enabled. It needs no token for a public project, so it is the API to call from browser code.

## Docs

Base: `https://docs.reearth.io/en/developer/cms/` (Japanese: replace `/en/` with `/ja/`)

| Topic | Page |
| --- | --- |
| What the Public API can and cannot do | `overview/public-api/` |
| Reading: setup, API keys for private projects | `getting-started/public-api-quickstart-read/` |
| Posting: Posting tab, allowed origins, request body, rate limit | `getting-started/public-api-quickstart-write/` |
| Guide: HTML form that saves to the CMS | `guides/external-form-public-api/` |
| Guide: GeoJSON on a map | `guides/geojson-map/` |
| Every endpoint and parameter | `public-api-reference/` |

Use only endpoints and parameters from the reference. Read the relevant page before writing code for a case this file does not cover.

## Public API or Integration API?

| The code… | Use |
| --- | --- |
| runs in a browser, reads published content, or submits anonymous data | Public API (this skill) |
| needs drafts, updates, deletes, publishing, or asset uploads | Integration API, from a server only |

Never put an integration token in browser code, in a static site, or in a build step that writes it into a page. Anyone can read it there, and it can create, change, and delete content across the workspace. If a browser feature needs something the Public API cannot do, it calls your own server, and the server holds the token.

## URLs

- Host: `https://api.cms.reearth.io`. Not `cms.reearth.io`, which is the CMS web app and answers API requests with 405.
- Read items: `GET /api/p/{workspace}/{project}/{model}`
- Read as GeoJSON: `GET /api/p/{workspace}/{project}/{model}.geojson`
- Post an item: `POST /api/p/{workspace}/{project}/{model}/items` — no `/models/` segment.

`{workspace}` and `{project}` take an ID or alias, `{model}` an ID or key.

## Reading items

- Response: `{"results": [...], "totalCount": n}`. Each item has `id`, its fields by key, and `$createdAt`/`$updatedAt`.
- Only published items appear. A new or edited item is invisible until it is published.
- A geometry field comes back as a GeoJSON geometry object, e.g. `{"type": "Point", "coordinates": [lng, lat]}`.
- `.geojson` returns a `FeatureCollection`. Each feature's `properties` holds the item's other fields. It can be passed straight to MapLibre or Leaflet.
- Render CMS text with `textContent`, MapLibre's `popup.setText()`, or an escaping template. Never insert it as HTML (`innerHTML`, `setHTML`): items can come from anonymous posts, so a field may contain markup.

### Pagination

Request pages explicitly and keep going until the last one:

```js
async function fetchAll(base) { // base = https://api.cms.reearth.io/api/p/{ws}/{project}/{model}
  const items = [];
  for (let page = 1; ; page++) {
    const res = await fetch(`${base}?page=${page}&limit=100`);
    if (!res.ok) throw new Error(`Re:Earth CMS ${res.status}`);
    const data = await res.json();
    items.push(...data.results);
    if (!data.hasMore) return items;
  }
}
```

Before you finish, call the real endpoint once (`curl` or `node`) with the user's workspace, project and model, and check that `totalCount` matches what the page will show.

- `limit` is the page size, at most 100. With `page`, the JSON response adds `page`, `limit`, `offset`, and `hasMore`.
- `.geojson` pages the same way but returns no `hasMore`: stop when a page has fewer features than `limit`.
- Do not rely on a request without `page` returning everything. It does today, but the reference documents a default page size of 50.

## Posting items

The body's `fields` is an object keyed by field key:

```js
const res = await fetch(`https://api.cms.reearth.io/api/p/${WS}/${PROJECT}/${MODEL}/items`, {
  method: "POST",
  headers: { "Content-Type": "application/json" },
  body: JSON.stringify({ fields: { name, email, message } }),
});
if (res.status !== 202) throw new Error(`Re:Earth CMS ${res.status}: ${await res.text()}`);
```

Before you finish, send one test submission with `curl` and the same URL and body, with `-H "Origin: <the site's origin>"`, and check for 202. A 403 means the Posting tab setup below is missing. Tell the user the test item exists so they can delete it.

- Success is `202`, with the new item's `id` and `fields`.
- `fields` is not the Integration API's array of `{key, type, value}`. An array gets `400 invalid_json` ("Request body is not valid JSON"), even though it is valid JSON.
- The item is created as a **Draft**. It does not appear in the Public API until someone publishes it in the CMS or through the Integration API. Tell the user this, or they will think submissions are lost.
- Not every field type can be posted. Check the reference before posting to a model with asset, reference, geometry, or other non-text fields.

### Setup the user must do in the CMS

Posting is off by default. In the project, **Public API** → **Posting** tab:

1. Add the site's origin under **Allowed Origins**, e.g. `https://example.com` or `http://localhost:8080` — scheme, host and port only, no path. The port must match: `localhost:3000` is a different origin from `localhost:8080`.
2. Turn on **Enable** for the model.
3. Click **Save Changes**.

Without these, a browser POST fails: the CORS preflight is refused (403) and the request returns `403 origin_not_allowed`. Say which origin you assumed.

### Submissions are not protected

The origin check applies only to requests with an `Origin` header, i.e. browsers. A script or `curl` without that header can post to any enabled model. Treat every submission as untrusted input: validate it, and review it before publishing.

## Before handing code to the user

- Host is `api.cms.reearth.io`; paths match the URLs above.
- No integration token anywhere in browser code or in files served to the browser.
- Reading: loops over pages with `page` + `limit`; renders CMS text as text, not HTML.
- Posting: `fields` is an object; success is checked as 202; the user is told to enable the model on the Posting tab, to add their exact origin, and that items arrive as Drafts.
- The code was run against the real project at least once (a read, or a test submission the user can delete).
