import { expect } from '@playwright/test';
import { createBdd } from 'playwright-bdd';

const { When, Then } = createBdd();

Then('the scene has drawn its first frame', async ({ page }) => {
  await expect(page.locator('[data-scene]')).toHaveAttribute('data-ready', 'true');
  await expect(page.locator('[data-scene] canvas')).toHaveCount(1);
});

Then('the scene is paused', async ({ page }) => {
  await expect(page.locator('[data-scene]')).toHaveAttribute('data-paused', 'true');
});

Then('the scene is playing', async ({ page }) => {
  await expect(page.locator('[data-scene]')).toHaveAttribute('data-paused', 'false');
});

When('the visitor presses {string}', async ({ page }, name: string) => {
  await page.getByRole('button', { name, exact: true }).click();
});
