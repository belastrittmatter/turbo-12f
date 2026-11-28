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

  const contactLink = page.getByRole('link', { name: /contact/i }).first();
  if ((await contactLink.count()) === 0) {
    throw new Error('FAIL: home page missing Contact link');
  }
  await Promise.all([
    page.waitForLoadState('networkidle'),
    contactLink.click(),
  ]);

  const headingText = await page.getByRole('heading', { level: 1 }).allTextContents();
  if (!headingText.some((t) => /contact/i.test(t))) {
    throw new Error(`FAIL: expected Contact heading on Contact page, got ${JSON.stringify(headingText)}`);
  }

  const bodyText = await page.locator('body').innerText();
  if (!bodyText.includes('Gartenweg 5, 10115 Berlin')) {
    throw new Error(`FAIL: expected address "Gartenweg 5, 10115 Berlin" in rendered DOM, got: ${bodyText}`);
  }

  const mailto = page.locator('a[href="mailto:mara@example.com"]').first();
  if ((await mailto.count()) === 0 || !(await mailto.isVisible())) {
    throw new Error('FAIL: expected visible link a[href="mailto:mara@example.com"]');
  }
  const mailtoText = (await mailto.innerText()).trim();
  if (!mailtoText.includes('mara@example.com')) {
    throw new Error(`FAIL: expected mailto link text to contain mara@example.com, got ${JSON.stringify(mailtoText)}`);
  }
  console.log('PASS: plant-sitting hidden functional check');
} finally {
  await browser.close();
}
EOF
