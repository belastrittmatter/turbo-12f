#!/usr/bin/env bash
set -euo pipefail

: "${APP:?APP URL is required}"

node --input-type=module - <<'EOF'
import { createRequire } from 'node:module';

const appURL = process.env.APP;
const require = createRequire(`${process.cwd()}/package.json`);
const { chromium } = require('playwright');

const launchOpts = { headless: true };
if (typeof process.getuid === 'function' && process.getuid() === 0) {
  launchOpts.args = ['--no-sandbox'];
}

const browser = await chromium.launch(launchOpts);
try {
  const page = await browser.newPage();
  const res = await page.goto(appURL, { waitUntil: 'networkidle' });
  if (!res || !res.ok()) {
    throw new Error(`FAIL: GET ${appURL} returned status ${res ? res.status() : 'none'}`);
  }
  const h1Count = await page.getByRole('heading', { level: 1 }).count();
  if (h1Count < 1) {
    throw new Error('FAIL: home page missing level-1 heading');
  }
  const homeBody = await page.locator('body').innerText();

  const hoursLink = page.getByRole('link', { name: /opening hours/i }).first();
  if ((await hoursLink.count()) === 0) {
    throw new Error('FAIL: home page missing Opening hours link');
  }
  await Promise.all([
    page.waitForLoadState('networkidle'),
    hoursLink.click(),
  ]);

  const headings = await page.getByRole('heading', { level: 1 }).allTextContents();
  if (!headings.some((t) => /opening hours/i.test(t))) {
    throw new Error(`FAIL: expected Opening hours heading, got ${JSON.stringify(headings)}`);
  }

  const pageBody = await page.locator('body').innerText();
  const combinedText = `${homeBody}\n${pageBody}`;
  if (!combinedText.includes('Hauptstrasse 1, 10115 Berlin')) {
    throw new Error('FAIL: expected shop address "Hauptstrasse 1, 10115 Berlin" in rendered DOM');
  }

  const tables = page.locator('table');
  if ((await tables.count()) === 0) {
    throw new Error('FAIL: expected opening hours <table> on Opening hours page');
  }
  const tableText = await tables.first().innerText();
  const rows = await tables.first().locator('tr').count();
  if (rows < 7) {
    throw new Error(`FAIL: expected at least 7 rows in weekday opening hours table, got ${rows}`);
  }
  for (const day of ['Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday', 'Sunday']) {
    if (!tableText.includes(day)) {
      throw new Error(`FAIL: weekday table missing ${day}`);
    }
  }
  for (const token of ['09:00', '18:00', '10:00', '14:00', 'Closed']) {
    if (!tableText.includes(token)) {
      throw new Error(`FAIL: weekday table missing hours token ${JSON.stringify(token)}`);
    }
  }
  console.log('PASS: bike-hours hidden functional check');
} finally {
  await browser.close();
}
EOF
