// Contest points screens (v2.2.0, stage J3), against the in-memory routes of
// tests/mocks/points.ts. Every state is swept at 375, 768, 1024 and 1440 px in
// light and dark (no sideways scroll, one h1, the title, axe); the flows cover
// the history with every row type, the empty state, the leaderboard shown and
// hidden, the viewer's own hidden line, points off, and keyboard only.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import { tabTo } from './keyboard';
import { EMPTY, FULL, HIDDEN_SELF, install, type PointsOptions } from './mocks/points';
import { THEMES, WIDTHS } from './audit/paths';

async function open(page: Page, options: PointsOptions, path = '/points') {
  await install(page, options);
  await page.goto(path);
}

async function settle(page: Page) {
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => resolve(null))));
}

const SCREENS: { name: string; options: PointsOptions; ready: (p: Page) => Promise<unknown> }[] = [
  { name: 'points', options: FULL, ready: (p) => expect(p.getByRole('table', { name: 'Leaderboard' })).toBeVisible() },
  { name: 'points-empty', options: EMPTY, ready: (p) => expect(p.getByText('Points appear when the contest is over for everyone and results are shown.')).toBeVisible() },
  { name: 'points-hidden-self', options: HIDDEN_SELF, ready: (p) => expect(p.getByText('You are hidden from leaderboards.')).toBeVisible() },
  { name: 'points-off', options: { on: false }, ready: (p) => expect(p.getByText('Contest points are off right now')).toBeVisible() },
];

for (const theme of THEMES) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme });

    for (const screen of SCREENS) {
      test(screen.name, async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 900 });
        await open(page, screen.options);
        await screen.ready(page);
        for (const width of WIDTHS) {
          await page.setViewportSize({ width, height: width < 768 ? 812 : 900 });
          await settle(page);
          const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          expect(overflow, `horizontal overflow at ${width}px`).toBeLessThanOrEqual(0);
          await expect(page.locator('h1')).toHaveCount(1);
          await expect(page).toHaveTitle('Contest points · podium');
          const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
          expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`), `axe at ${width}px`).toEqual([]);
        }
      });
    }
  });
}

test.describe('contest points flows', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test('total, contests taken and every history row type', async ({ page }) => {
    await open(page, FULL);
    await expect(page.getByRole('heading', { name: 'Your points' })).toBeVisible();
    await expect(page.locator('.figure')).toHaveText('116');
    await expect(page.getByText('At least one Submit in a graded contest counts. Run does not.')).toBeVisible();
    const history = page.getByRole('list').filter({ hasText: 'Week 6' });
    await expect(history.getByRole('listitem')).toHaveCount(4);
    await expect(history).toContainText('Best result: place 3 of 20');
    await expect(history).toContainText('Best result: place 18 of 20');
    await expect(history).toContainText('Removed after integrity review');
    await expect(history).toContainText('not counted');
    await expect(history).toContainText('Adjusted by staff');
    await expect(history).toContainText('+10');
    await expect(history).toContainText('+91');
  });

  test('a total below 0 shows as 0', async ({ page }) => {
    await open(page, { ...FULL, total: -5 });
    await expect(page.locator('.figure')).toHaveText('0');
  });

  test('empty state', async ({ page }) => {
    await open(page, EMPTY);
    await expect(page.locator('.figure')).toHaveText('0');
    await expect(page.getByText('Points appear when the contest is over for everyone and results are shown.')).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Leaderboard' })).toHaveCount(0);
  });

  test('the leaderboard is a table with the own line marked', async ({ page }) => {
    await open(page, FULL);
    const table = page.getByRole('table', { name: 'Leaderboard' });
    await expect(table.getByRole('columnheader')).toHaveText(['Place', 'Name', 'Points', 'Contests']);
    await expect(table.getByRole('row')).toHaveCount(4);
    await expect(table.locator('tr.mine')).toHaveCount(1);
    await expect(table.locator('tr.mine')).toContainText('Student 2');
    await expect(table.locator('tr.mine')).toContainText('(you)');
  });

  test('a hidden leaderboard leaves its area out and the history stays', async ({ page }) => {
    await open(page, { ...FULL, board: null });
    await expect(page.getByRole('heading', { name: 'History' })).toBeVisible();
    await expect(page.getByRole('heading', { name: 'Leaderboard' })).toHaveCount(0);
    await expect(page.getByRole('table')).toHaveCount(0);
  });

  test('a student hidden from leaderboards still sees their own line, with the way back', async ({ page }) => {
    await open(page, HIDDEN_SELF);
    await expect(page.getByRole('table', { name: 'Leaderboard' }).getByRole('row')).toHaveCount(3);
    await expect(page.getByText('You: 116 points, 2 graded contests.')).toBeVisible();
    await page.getByRole('link', { name: 'your settings' }).click();
    await expect(page).toHaveURL(/\/me$/);
  });

  test('points off: no link in the navigation and a plain page at /points', async ({ page }) => {
    await open(page, { on: false }, '/');
    const nav = page.getByRole('navigation', { name: 'Main' });
    await expect(nav.getByRole('link', { name: 'Contests' })).toBeVisible();
    await expect(nav.getByRole('link', { name: 'Points' })).toHaveCount(0);
    await page.goto('/points');
    await expect(page.getByText('Contest points are off right now')).toBeVisible();
    await expect(page.getByRole('link', { name: 'Back to your contests' })).toBeVisible();
  });

  test('points on: the link shows and opens the page', async ({ page }) => {
    await open(page, FULL, '/');
    await page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Points' }).click();
    await expect(page).toHaveURL(/\/points$/);
    await expect(page.getByRole('heading', { name: 'Contest points', level: 1 })).toBeVisible();
  });

  test('keyboard only: tab to the Points link, open it, reach the settings link', async ({ page }) => {
    await open(page, HIDDEN_SELF, '/');
    await tabTo(page, page.getByRole('navigation', { name: 'Main' }).getByRole('link', { name: 'Points' }));
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/points$/);
    await tabTo(page, page.getByRole('link', { name: 'your settings' }));
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/\/me$/);
  });
});
