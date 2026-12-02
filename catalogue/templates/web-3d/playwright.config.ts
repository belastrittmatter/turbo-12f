import { defineConfig } from '@playwright/test';
import { defineBddConfig } from 'playwright-bdd';

const testDir = defineBddConfig({
  features: 'e2e/features/**/*.feature',
  steps: ['e2e/steps/**/*.ts', 'e2e/t12/**/*.ts'],
  missingSteps: 'fail-on-run',
});

export default defineConfig({
  testDir,
  reporter: [['json', { outputFile: 'reports/e2e/results.json' }], ['line']],
  workers: 1,
  // A reduced-motion browser starts the 3D scene paused, so every screen shot of it is the same frame.
  use: { baseURL: 'http://127.0.0.1:8787', reducedMotion: 'reduce' },
  webServer: { command: 'npm run e2e:serve', url: 'http://127.0.0.1:8787/healthz', reuseExistingServer: false, timeout: 120_000 },
  projects: [{ name: 'chromium', use: { browserName: 'chromium' } }],
});
