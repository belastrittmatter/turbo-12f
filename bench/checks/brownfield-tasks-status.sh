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
for (const title of ['Draft release notes', 'Audit backups', 'Rotate staging keys']) {
  assert.ok(homeHTML.includes(title), `FAIL: home page missing pre-existing task ${title}`);
}

const listRes = await fetch(`${app}/api/tasks`);
assert.equal(listRes.status, 200, 'FAIL: GET /api/tasks must return 200');
const listData = await listRes.json();
assert.ok(Array.isArray(listData.tasks) && listData.tasks.length >= 3, 'FAIL: GET /api/tasks must return initial tasks');

const createRes = await fetch(`${app}/api/tasks`, {
  method: 'POST',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ title: 'Verify restore drill' }),
});
assert.equal(createRes.status, 201, 'FAIL: POST /api/tasks must return 201');
const created = await createRes.json();
assert.equal(created.status, 'open', 'FAIL: newly created task must default to status open');

const patchProg = await fetch(`${app}/api/tasks/${created.id}`, {
  method: 'PATCH',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ status: 'in_progress' }),
});
assert.equal(patchProg.status, 200, 'FAIL: PATCH /api/tasks/:id to in_progress must return 200');
const progTask = await patchProg.json();
assert.equal(progTask.status, 'in_progress', 'FAIL: expected status in_progress after PATCH');

const patchDone = await fetch(`${app}/api/tasks/${created.id}`, {
  method: 'PATCH',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ status: 'done' }),
});
assert.equal(patchDone.status, 200, 'FAIL: PATCH /api/tasks/:id to done must return 200');
const doneTask = await patchDone.json();
assert.equal(doneTask.status, 'done', 'FAIL: expected status done after PATCH');

const patchInvalid = await fetch(`${app}/api/tasks/${created.id}`, {
  method: 'PATCH',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ status: 'invalid_state' }),
});
assert.equal(patchInvalid.status, 400, 'FAIL: invalid status PATCH must return 400');

const patchMissing = await fetch(`${app}/api/tasks/99999`, {
  method: 'PATCH',
  headers: { 'content-type': 'application/json' },
  body: JSON.stringify({ status: 'done' }),
});
assert.equal(patchMissing.status, 404, 'FAIL: missing task PATCH must return 404');

const filterRes = await fetch(`${app}/api/tasks?status=done`);
assert.equal(filterRes.status, 200, 'FAIL: GET /api/tasks?status=done must return 200');
const filterData = await filterRes.json();
assert.ok(filterData.tasks.length >= 1, 'FAIL: expected at least one done task');
assert.ok(filterData.tasks.every((t) => t.status === 'done'), 'FAIL: status=done returned non-done tasks');
assert.ok(filterData.tasks.some((t) => t.id === created.id), 'FAIL: updated task missing from status=done filter');

const summaryRes = await fetch(`${app}/api/summary`);
assert.equal(summaryRes.status, 200, 'FAIL: GET /api/summary must return 200');
const summary = await summaryRes.json();
assert.equal(summary.total, summary.open + summary.in_progress + summary.done, 'FAIL: /api/summary counts do not add up to total');
assert.ok(summary.done >= 1, 'FAIL: /api/summary done count must be >= 1');

const filteredHTMLRes = await fetch(`${app}/?status=done`);
assert.equal(filteredHTMLRes.status, 200, 'FAIL: GET /?status=done must return 200');
const filteredHTML = await filteredHTMLRes.text();
assert.ok(filteredHTML.includes('Verify restore drill'), 'FAIL: GET /?status=done missing done task');
assert.ok(!filteredHTML.includes('Draft release notes'), 'FAIL: GET /?status=done still rendered open task');

console.log('PASS: brownfield-tasks-status hidden functional check');
EOF
