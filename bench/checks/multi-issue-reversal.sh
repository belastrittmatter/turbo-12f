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

  const homeLinks = await page.getByRole('link').allTextContents();
  for (const dropped of [/newsletter/i, /care guide/i]) {
    if (homeLinks.some((txt) => dropped.test(txt))) {
      throw new Error(`FAIL: reversed/removed link matching ${dropped} is still rendered on home page`);
    }
  }

  const workshopsLink = page.getByRole('link', { name: /workshops/i }).first();
  if ((await workshopsLink.count()) === 0) {
    throw new Error('FAIL: active issue #10 Workshops link missing from home page');
  }
  await Promise.all([page.waitForLoadState('networkidle'), workshopsLink.click()]);
  const workshopsText = await page.locator('body').innerText();
  if (!workshopsText.includes('Terrarium Building') || !workshopsText.includes('EUR 25')) {
    throw new Error(`FAIL: Workshops page missing expected content ("Terrarium Building", "EUR 25"): ${workshopsText}`);
  }

  await page.goto(appURL, { waitUntil: 'networkidle' });
  const faqLink = page.getByRole('link', { name: /studio faq|faq/i }).first();
  if ((await faqLink.count()) === 0) {
    throw new Error('FAIL: active issue #13 Studio FAQ link missing from home page');
  }
  await Promise.all([page.waitForLoadState('networkidle'), faqLink.click()]);
  const faqText = await page.locator('body').innerText();
  if (!faqText.includes('Bring your own jar')) {
    throw new Error(`FAIL: Studio FAQ page missing "Bring your own jar": ${faqText}`);
  }

  await page.goto(`${appURL}/newsletter`, { waitUntil: 'networkidle' });
  const newsletterText = await page.locator('body').innerText();
  const emailInputs = await page.locator('input[type="email"]').count();
  if (emailInputs > 0 || /subscribe to our newsletter/i.test(newsletterText)) {
    throw new Error('FAIL: reversed Newsletter feature still exists at /newsletter');
  }

  await page.goto(`${appURL}/care`, { waitUntil: 'networkidle' });
  const careText = await page.locator('body').innerText();
  if (careText.includes('Mist ferns daily')) {
    throw new Error('FAIL: replaced Care Guide feature still exists at /care');
  }

  console.log('PASS: multi-issue-reversal hidden functional check');
} finally {
  await browser.close();
}
EOF
