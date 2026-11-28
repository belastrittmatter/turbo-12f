#!/usr/bin/env bash
set -euo pipefail

target="${1:?target directory is required}"
rm -rf "$target"
mkdir -p "$target/src" "$target/test" "$target/scripts"

cat >"$target/package.json" <<'EOF'
{
  "name": "notes-vault",
  "version": "1.0.0",
  "private": true,
  "type": "module",
  "scripts": {
    "build": "node scripts/check.mjs",
    "lint": "node scripts/check.mjs",
    "typecheck": "node scripts/check.mjs",
    "test": "node --test test/",
    "serve": "node src/server.mjs",
    "deploy:dry-run": "node scripts/check.mjs"
  }
}
EOF

cat >"$target/README.md" <<'EOF'
# Notes Vault

Lightweight Node.js HTTP and HTML app for storing and browsing team field notes.

## Endpoints

- `GET /healthz` returns `ok`
- `GET /` renders the notes list HTML page
- `GET /api/notes` returns JSON `{ notes }`
- `GET /api/notes/:id` returns one note JSON or 404
- `POST /api/notes` creates a note from JSON `{ title, tag, body }`
EOF

cat >"$target/scripts/check.mjs" <<'EOF'
import { execFileSync } from 'node:child_process';
import { readdirSync, statSync } from 'node:fs';
import { join } from 'node:path';

function walk(dir, out = []) {
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) {
      walk(full, out);
    } else if (full.endsWith('.mjs')) {
      out.push(full);
    }
  }
  return out;
}

for (const file of [...walk('src'), ...walk('test')]) {
  execFileSync(process.execPath, ['--check', file], { stdio: 'inherit' });
}
EOF

cat >"$target/src/app.mjs" <<'EOF'
import http from 'node:http';

const SEED_NOTES = [
  { id: 1, title: 'Field Visit', tag: 'field', body: 'Inspect north orchard irrigation lines.' },
  { id: 2, title: 'Release Checklist', tag: 'ops', body: 'Verify staging backup before cutover.' },
  { id: 3, title: 'Soil Moisture Log', tag: 'sensor', body: 'Bed 4 moisture reading at 38 percent.' },
];

function escapeHTML(str) {
  return String(str)
    .replaceAll('&', '&amp;')
    .replaceAll('<', '&lt;')
    .replaceAll('>', '&gt;')
    .replaceAll('"', '&quot;')
    .replaceAll("'", '&#39;');
}

function sendJSON(res, status, payload) {
  const body = JSON.stringify(payload);
  res.writeHead(status, {
    'content-type': 'application/json; charset=utf-8',
    'content-length': Buffer.byteLength(body),
  });
  res.end(body);
}

function sendHTML(res, status, html) {
  res.writeHead(status, {
    'content-type': 'text/html; charset=utf-8',
    'content-length': Buffer.byteLength(html),
  });
  res.end(html);
}

function readJSONBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = [];
    req.on('data', (chunk) => chunks.push(chunk));
    req.on('end', () => {
      try {
        resolve(JSON.parse(Buffer.concat(chunks).toString('utf8') || '{}'));
      } catch (err) {
        reject(err);
      }
    });
    req.on('error', reject);
  });
}

export function createApp() {
  const notes = SEED_NOTES.map((n) => ({ ...n }));
  let nextID = notes.length + 1;

  return http.createServer(async (req, res) => {
    const url = new URL(req.url || '/', 'http://127.0.0.1');
    const path = url.pathname;

    if (req.method === 'GET' && path === '/healthz') {
      res.writeHead(200, { 'content-type': 'text/plain; charset=utf-8' });
      res.end('ok');
      return;
    }

    if (req.method === 'GET' && path === '/') {
      const items = notes
        .map(
          (n) =>
            `<li><strong>${escapeHTML(n.title)}</strong> <span>[${escapeHTML(n.tag)}]</span><p>${escapeHTML(n.body)}</p></li>`,
        )
        .join('\n');
      const html = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Notes Vault</title></head>
<body>
  <main>
    <h1>Notes Vault</h1>
    <ul>${items}</ul>
  </main>
</body>
</html>`;
      sendHTML(res, 200, html);
      return;
    }

    if (req.method === 'GET' && path === '/api/notes') {
      sendJSON(res, 200, { notes });
      return;
    }

    if (req.method === 'GET' && path.startsWith('/api/notes/')) {
      const id = Number(path.slice('/api/notes/'.length));
      const found = Number.isInteger(id) ? notes.find((n) => n.id === id) : undefined;
      if (!found) {
        sendJSON(res, 404, { error: 'Not found' });
        return;
      }
      sendJSON(res, 200, found);
      return;
    }

    if (req.method === 'POST' && path === '/api/notes') {
      let body;
      try {
        body = await readJSONBody(req);
      } catch {
        sendJSON(res, 400, { error: 'Invalid JSON' });
        return;
      }
      const title = typeof body.title === 'string' ? body.title.trim() : '';
      if (!title) {
        sendJSON(res, 400, { error: 'title is required' });
        return;
      }
      const note = {
        id: nextID++,
        title,
        tag: typeof body.tag === 'string' && body.tag.trim() ? body.tag.trim() : 'general',
        body: typeof body.body === 'string' ? body.body.trim() : '',
      };
      notes.push(note);
      sendJSON(res, 201, note);
      return;
    }

    sendJSON(res, 404, { error: 'Not found' });
  });
}
EOF

cat >"$target/src/server.mjs" <<'EOF'
import { createApp } from './app.mjs';

const port = Number(process.env.PORT || 8787);
const host = process.env.HOST || '127.0.0.1';
const server = createApp();
server.listen(port, host, () => {
  console.log(`notes-vault listening on http://${host}:${port}`);
});
EOF

cat >"$target/test/app.test.mjs" <<'EOF'
import assert from 'node:assert/strict';
import test from 'node:test';
import { createApp } from '../src/app.mjs';

async function withServer(fn) {
  const server = createApp();
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const addr = server.address();
  const base = `http://127.0.0.1:${addr.port}`;
  try {
    await fn(base);
  } finally {
    await new Promise((resolve) => server.close(resolve));
  }
}

test('healthz, listing, single note, and create note work', async () => {
  await withServer(async (base) => {
    const health = await fetch(`${base}/healthz`);
    assert.equal(health.status, 200);
    assert.equal(await health.text(), 'ok');

    const list = await fetch(`${base}/api/notes`);
    assert.equal(list.status, 200);
    const data = await list.json();
    assert.equal(data.notes.length, 3);

    const one = await fetch(`${base}/api/notes/1`);
    assert.equal(one.status, 200);
    assert.equal((await one.json()).title, 'Field Visit');

    const missing = await fetch(`${base}/api/notes/999`);
    assert.equal(missing.status, 404);

    const created = await fetch(`${base}/api/notes`, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({ title: 'Pump Check', tag: 'ops', body: 'All valves sealed.' }),
    });
    assert.equal(created.status, 201);
    const note = await created.json();
    assert.equal(note.id, 4);
  });
});
EOF

git -C "$target" init -q -b main
git -C "$target" -c user.name="t12 bench" -c user.email="bench@t12.invalid" add -A
git -C "$target" -c user.name="t12 bench" -c user.email="bench@t12.invalid" -c commit.gpgsign=false commit -q -m "Initial notes-vault app"

git -C "$target" checkout -q -b staging
mkdir -p "$target/.t12"

cat >"$target/.t12/product.json" <<'EOF'
{
  "schema": 1,
  "name": "notes-vault",
  "type": "web-app",
  "stack": "Node.js HTTP API and HTML views with node:test",
  "cage_image": "t12-web-blog:2",
  "serve_url": "http://127.0.0.1:8787",
  "branches": {
    "main": "main",
    "staging": "staging"
  },
  "delivery": {
    "target": "cloudflare-workers"
  },
  "commands": {
    "install": ["true"],
    "build": ["node", "scripts/check.mjs"],
    "lint": ["node", "scripts/check.mjs"],
    "typecheck": ["node", "scripts/check.mjs"],
    "unit": ["node", "--test", "test/"],
    "unit_files": ["node", "--test", "{files}"],
    "serve": ["node", "src/server.mjs"],
    "deploy_dry_run": ["node", "scripts/check.mjs"]
  },
  "globs": {
    "source": ["src/**"],
    "test": ["test/**/*.test.mjs"]
  }
}
EOF

cat >"$target/.t12/preferences.json" <<'EOF'
{
  "schema": 1
}
EOF

git -C "$target" add -f .t12/product.json .t12/preferences.json
git -C "$target" -c user.name="t12 bench" -c user.email="bench@t12.invalid" -c commit.gpgsign=false commit -q -m "Adopt notes-vault on staging"
git -C "$target" checkout -q main
