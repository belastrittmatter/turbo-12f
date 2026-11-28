#!/usr/bin/env bash
set -euo pipefail

: "${APP:?APP URL is required}"

node --input-type=module - <<'EOF'
import assert from 'node:assert/strict';

const app = process.env.APP;

const health = await fetch(`${app}/healthz`);
assert.equal(health.status, 200, 'FAIL: GET /healthz must return 200');
assert.equal((await health.text()).trim(), 'ok', 'FAIL: GET /healthz must return ok');

const homeRes = await fetch(`${app}/`);
assert.equal(homeRes.status, 200, 'FAIL: GET / must return 200');
const homeHTML = await homeRes.text();
for (const title of ['Field Visit', 'Release Checklist', 'Soil Moisture Log']) {
  assert.ok(homeHTML.includes(title), `FAIL: home page missing pre-existing note ${title}`);
}
assert.ok(homeHTML.includes('<form') && (homeHTML.includes('name="q"') || homeHTML.includes("name='q'")),
  'FAIL: home page missing search form with q input');

const listRes = await fetch(`${app}/api/notes`);
assert.equal(listRes.status, 200, 'FAIL: GET /api/notes must return 200');
const listData = await listRes.json();
assert.ok(Array.isArray(listData.notes) && listData.notes.length >= 3, 'FAIL: GET /api/notes must return pre-existing notes');

const oneRes = await fetch(`${app}/api/notes/1`);
assert.equal(oneRes.status, 200, 'FAIL: GET /api/notes/1 must return 200');
const oneData = await oneRes.json();
assert.equal(oneData.title, 'Field Visit', 'FAIL: GET /api/notes/1 title mismatch');

const missingRes = await fetch(`${app}/api/notes/9999`);
assert.equal(missingRes.status, 404, 'FAIL: GET /api/notes/9999 must return 404');

const createRes = await fetch(`${app}/api/notes`, {
  method: 'POST',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ title: 'Canopy Audit', tag: 'field', body: 'Check greenhouse roof' }),
});
assert.equal(createRes.status, 201, 'FAIL: POST /api/notes must return 201');
const created = await createRes.json();
assert.equal(created.title, 'Canopy Audit', 'FAIL: created note title mismatch');

const qRes = await fetch(`${app}/api/notes?q=MOISTURE`);
assert.equal(qRes.status, 200, 'FAIL: GET /api/notes?q=MOISTURE must return 200');
const qData = await qRes.json();
assert.equal(qData.notes.length, 1, `FAIL: expected 1 note matching q=MOISTURE, got ${qData.notes.length}`);
assert.equal(qData.notes[0].title, 'Soil Moisture Log', 'FAIL: q=MOISTURE returned wrong note');

const tagRes = await fetch(`${app}/api/notes?tag=ops`);
assert.equal(tagRes.status, 200, 'FAIL: GET /api/notes?tag=ops must return 200');
const tagData = await tagRes.json();
assert.equal(tagData.notes.length, 1, `FAIL: expected 1 note matching tag=ops, got ${tagData.notes.length}`);
assert.equal(tagData.notes[0].title, 'Release Checklist', 'FAIL: tag=ops returned wrong note');

const comboRes = await fetch(`${app}/api/notes?tag=field&q=canopy`);
assert.equal(comboRes.status, 200, 'FAIL: GET /api/notes?tag=field&q=canopy must return 200');
const comboData = await comboRes.json();
assert.equal(comboData.notes.length, 1, 'FAIL: combined tag+q filter must return Canopy Audit');
assert.equal(comboData.notes[0].title, 'Canopy Audit', 'FAIL: combined tag+q filter returned wrong note');

const filteredHome = await fetch(`${app}/?q=moisture`);
assert.equal(filteredHome.status, 200, 'FAIL: GET /?q=moisture must return 200');
const filteredHTML = await filteredHome.text();
assert.ok(filteredHTML.includes('Soil Moisture Log'), 'FAIL: GET /?q=moisture missing matching note');
assert.ok(!filteredHTML.includes('Release Checklist'), 'FAIL: GET /?q=moisture still rendered non-matching note');

console.log('PASS: brownfield-notes-search hidden functional check');
EOF
