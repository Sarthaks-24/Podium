// The Ratings tab of the Dashboard (v2.2.0, stage K) as an admin and as the
// owner, against the in-memory routes of tests/mocks/ratings.ts. Every state is
// swept at 375, 768, 1024 and 1440 px in light and dark (no sideways scroll,
// one h1, axe); the flows cover the owner-only controls, the real name beside
// every battle name, reasons on every edit, paging, End battle, and keyboard
// only. The tab is a lazy chunk: nothing of it loads before the tab opens.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import { tabTo } from './keyboard';
import { install, type RatingsOptions } from './mocks/ratings';
import { THEMES, WIDTHS } from './audit/paths';

async function open(page: Page, options: RatingsOptions, path = '/admin/dashboard?tab=ratings') {
  const state = await install(page, options);
  await page.goto(path);
  return state;
}

const ready = (page: Page) => expect(page.getByRole('heading', { name: 'Students' })).toBeVisible();
const studentRow = (page: Page, name: string) => page.locator('table.ratings tbody tr').filter({ has: page.getByRole('rowheader', { name: new RegExp(name) }) });

async function settle(page: Page) {
  await page.evaluate(() => document.fonts.ready);
  await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => resolve(null))));
}

const CASES: { name: string; options: RatingsOptions }[] = [
  { name: 'admin', options: { who: 'admin' } },
  { name: 'owner', options: { who: 'owner' } },
  { name: 'owner, points off', options: { who: 'owner', pointsOn: false } },
];

for (const theme of THEMES) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme });

    for (const c of CASES) {
      test(`sweep: ${c.name}`, async ({ page }) => {
        await page.setViewportSize({ width: 1440, height: 900 });
        await open(page, c.options);
        await ready(page);
        for (const width of WIDTHS) {
          await page.setViewportSize({ width, height: width < 768 ? 812 : 900 });
          await settle(page);
          const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
          expect(overflow, `horizontal overflow at ${width}px`).toBeLessThanOrEqual(0);
          await expect(page.locator('h1')).toHaveCount(1);
          const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
          expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`), `axe at ${width}px`).toEqual([]);
        }
      });
    }

    test('sweep: the reason dialog and a battle view', async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await open(page, { who: 'owner' });
      await ready(page);
      await page.getByRole('button', { name: 'View battle M4TN' }).click();
      await expect(page.getByRole('heading', { name: 'Battle M4TN' })).toBeVisible();
      await studentRow(page, 'Asha Rao').getByRole('button', { name: 'Edit rating of Asha Rao' }).click();
      await expect(page.getByRole('dialog', { name: 'Edit rating for Asha Rao' })).toBeVisible();
      for (const width of WIDTHS) {
        await page.setViewportSize({ width, height: width < 768 ? 812 : 900 });
        await settle(page);
        const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
        expect(overflow, `horizontal overflow at ${width}px`).toBeLessThanOrEqual(0);
        const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
        expect(results.violations.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(' ')).join(', ')}`), `axe at ${width}px`).toEqual([]);
      }
    });
  });
}

test.describe('ratings tab as an admin', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test('no owner-only control, current values read-only', async ({ page }) => {
    await open(page, { who: 'admin' });
    await ready(page);
    await expect(page.getByRole('button', { name: /Edit rating/ })).toHaveCount(0);
    await expect(page.getByRole('button', { name: /Set contest points/ })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Save battle settings' })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Save points setting' })).toHaveCount(0);
    await expect(page.getByLabel('Players per room')).toHaveCount(0);
    await expect(page.getByText('Only an owner changes the settings below.')).toBeVisible();
    await expect(page.getByText('While a contest is running')).toBeVisible();
    // The admin's own switches and actions stay.
    await expect(page.getByRole('checkbox', { name: 'Show the battle leaderboard to students' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Block Asha Rao' })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Reset battle name of Asha Rao' })).toBeVisible();
  });

  test('a battle name never shows without the real name', async ({ page }) => {
    await open(page, { who: 'admin' });
    await ready(page);
    for (const [battle, real] of [['Fast Fox', 'Asha Rao'], ['Night Owl', 'Kabir Rao']]) {
      const rows = page.locator('table.ratings tbody tr').filter({ hasText: battle });
      await expect(rows).toHaveCount(1);
      await expect(rows.first()).toContainText(real);
    }
    // Battles list: the host's battle name sits beside the real name.
    const hostRow = page.locator('table.battles tbody tr').filter({ hasText: 'Night Owl' });
    await expect(hostRow).toContainText('Kabir Rao (battle name Night Owl)');
    await page.getByRole('button', { name: 'View battle M4TN' }).click();
    const view = page.locator('table.results tbody tr');
    await expect(view).toHaveCount(2);
    for (const [battle, real] of [['Fast Fox', 'Asha Rao'], ['Night Owl', 'Kabir Rao']]) {
      await expect(view.filter({ hasText: battle })).toContainText(`${real} (battle name ${battle})`);
    }
  });

  test('an admin can block with a reason, and the server refusing an owner-only edit shows', async ({ page }) => {
    const state = await open(page, { who: 'admin' });
    await ready(page);
    await page.getByRole('button', { name: 'Block Asha Rao' }).click();
    const dialog = page.getByRole('dialog', { name: 'Block Asha Rao from battles' });
    await dialog.getByRole('button', { name: 'Block', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Write the reason for the change.');
    await dialog.getByLabel('Reason').fill('spamming rooms');
    await dialog.getByRole('button', { name: 'Block', exact: true }).click();
    await expect(dialog).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'PUT', path: '/api/admin/battles/blocks/7', body: { reason: 'spamming rooms' } });
    await expect(studentRow(page, 'Asha Rao')).toContainText('Blocked from battles');
    await expect(page.getByRole('button', { name: 'Unblock Asha Rao' })).toBeVisible();
  });
});

test.describe('ratings tab as the owner', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test('the tab is a separate chunk that loads only when opened', async ({ page }) => {
    const chunks: string[] = [];
    page.on('request', (req) => {
      if (/RatingsTab/.test(req.url())) chunks.push(req.url());
    });
    await install(page, { who: 'owner' });
    await page.goto('/admin/dashboard');
    await expect(page.getByRole('heading', { name: 'The list' })).toBeVisible();
    expect(chunks).toEqual([]);
    await page.getByRole('tab', { name: 'Ratings' }).click();
    await ready(page);
    expect(chunks.length).toBeGreaterThan(0);
  });

  test('lists students with every column, battle name and points', async ({ page }) => {
    await open(page, { who: 'owner' });
    await ready(page);
    const asha = studentRow(page, 'Asha Rao');
    await expect(asha).toContainText('asha@college.edu');
    await expect(asha).toContainText('Fast Fox');
    await expect(asha).toContainText('1284');
    await expect(asha).toContainText('212');
    await expect(studentRow(page, 'Kabir Rao')).toContainText('Blocked from battles');
    await expect(studentRow(page, 'Meera Iyer')).toContainText('Not set');
    await expect(studentRow(page, 'Meera Iyer').getByRole('button', { name: /Reset battle name/ })).toBeDisabled();
  });

  test('search by real name, email and battle name', async ({ page }) => {
    await open(page, { who: 'owner' });
    await ready(page);
    const rows = page.locator('table.ratings tbody tr');
    await page.getByLabel('Find a student').fill('night owl');
    await expect(rows).toHaveCount(1);
    await expect(rows.first()).toContainText('Kabir Rao');
    await page.getByLabel('Find a student').fill('meera@');
    await expect(rows).toHaveCount(1);
    await page.getByLabel('Find a student').fill('asha');
    await expect(rows).toHaveCount(1);
    await page.getByLabel('Find a student').fill('zzz');
    await expect(page.getByText('Nobody matches. Clear the search.')).toBeVisible();
  });

  test('pages 50 at a time', async ({ page }) => {
    await open(page, { who: 'owner', many: 60 });
    await ready(page);
    const rows = page.locator('table.ratings tbody tr');
    await expect(rows).toHaveCount(50);
    await expect(page.getByText('Showing 1 to 50 of 63', { exact: true })).toBeVisible();
    await expect(page.locator('#ratings-prev')).toBeDisabled();
    await page.locator('#ratings-next').click();
    await expect(rows).toHaveCount(13);
    await expect(page.locator('#ratings-next')).toBeDisabled();
    await expect(page.locator('#ratings-prev')).toBeFocused();
  });

  test('edit rating needs a reason and a number in range', async ({ page }) => {
    const state = await open(page, { who: 'owner' });
    await ready(page);
    await page.getByRole('button', { name: 'Edit rating of Asha Rao' }).click();
    const dialog = page.getByRole('dialog', { name: 'Edit rating for Asha Rao' });
    await expect(dialog.getByLabel('New rating')).toHaveValue('1284');
    await dialog.getByLabel('New rating').fill('9000');
    await dialog.getByLabel('Reason').fill('seed');
    await dialog.getByRole('button', { name: 'Edit rating', exact: true }).click();
    await expect(dialog.getByRole('alert')).toContainText('from -5000 to 5000');
    await dialog.getByLabel('New rating').fill('1500');
    await dialog.getByLabel('Reason').fill('   ');
    await dialog.getByRole('button', { name: 'Edit rating', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Write the reason for the change.');
    await dialog.getByLabel('Reason').fill('seeded from the old league');
    await dialog.getByRole('button', { name: 'Edit rating', exact: true }).click();
    await expect(dialog).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'PUT', path: '/api/admin/battles/ratings/7', body: { rating: 1500, reason: 'seeded from the old league' } });
    await expect(studentRow(page, 'Asha Rao')).toContainText('1500');
  });

  test('set contest points refuses below 0 and sends the total with the reason', async ({ page }) => {
    const state = await open(page, { who: 'owner' });
    await ready(page);
    await page.getByRole('button', { name: 'Set contest points of Meera Iyer' }).click();
    const dialog = page.getByRole('dialog', { name: 'Set contest points for Meera Iyer' });
    await dialog.getByLabel('New total').fill('-4');
    await dialog.getByLabel('Reason').fill('appeal upheld');
    await dialog.getByRole('button', { name: 'Set points', exact: true }).click();
    await expect(dialog.getByRole('alert')).toContainText("A total can't be below 0.");
    expect(state.calls.filter((c) => c.path.startsWith('/api/admin/points/'))).toEqual([]);
    await dialog.getByLabel('New total').fill('120');
    await dialog.getByRole('button', { name: 'Set points', exact: true }).click();
    await expect(dialog).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'PUT', path: '/api/admin/points/9', body: { total: 120, reason: 'appeal upheld' } });
    await expect(studentRow(page, 'Meera Iyer')).toContainText('120');
  });

  test('reset name, unblock and End battle reuse the action word', async ({ page }) => {
    const state = await open(page, { who: 'owner' });
    await ready(page);
    await page.getByRole('button', { name: 'Reset battle name of Asha Rao' }).click();
    let confirm = page.getByRole('dialog', { name: 'Reset the battle name of Asha Rao?' });
    await confirm.getByRole('button', { name: 'Reset name' }).click();
    await expect(confirm).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'POST', path: '/api/admin/battles/names/7/reset', body: null });
    await expect(studentRow(page, 'Asha Rao')).toContainText('Asha');

    await page.getByRole('button', { name: 'Unblock Kabir Rao' }).click();
    confirm = page.getByRole('dialog', { name: 'Unblock Kabir Rao?' });
    await confirm.getByRole('button', { name: 'Unblock' }).click();
    await expect(confirm).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'DELETE', path: '/api/admin/battles/blocks/8', body: null });
    await expect(studentRow(page, 'Kabir Rao')).not.toContainText('Blocked from battles');

    await page.getByRole('button', { name: 'End battle K7QZ' }).click();
    confirm = page.getByRole('dialog', { name: 'End battle K7QZ?' });
    await confirm.getByRole('button', { name: 'End battle' }).click();
    await expect(confirm).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'POST', path: '/api/admin/battles/2/end', body: null });
    await expect(page.getByRole('button', { name: 'End battle K7QZ' })).toHaveCount(0);
  });

  test('battle settings and the points switch save; the leaderboard switches act at once', async ({ page }) => {
    const state = await open(page, { who: 'owner' });
    await ready(page);
    await page.getByLabel('Players per room').fill('20');
    await page.getByRole('button', { name: 'Save battle settings' }).click();
    await expect(page.getByRole('alert').filter({ hasText: 'Players per room must be a whole number from 2 to 15.' })).toBeVisible();
    await page.getByLabel('Players per room').fill('8');
    await page.getByLabel('Allow battles while a contest is running').uncheck();
    await page.getByRole('button', { name: 'Save battle settings' }).click();
    await expect.poll(() => state.battles.players_max).toBe(8);
    expect(state.battles.during_contest).toBe(false);

    await page.getByRole('checkbox', { name: 'Show the battle leaderboard to students' }).check();
    await expect.poll(() => state.battles.leaderboard_shown).toBe(true);
    await page.getByRole('checkbox', { name: 'Show the points leaderboard to students' }).check();
    await expect.poll(() => state.points.leaderboard_shown).toBe(true);

    await page.getByLabel('Contest points are on').uncheck();
    await page.getByRole('button', { name: 'Save points setting' }).click();
    await expect.poll(() => state.points.points_on).toBe(false);
    await expect(page.getByText('Contest points are off, so those columns read Off.')).toBeVisible();
    await expect(page.getByRole('button', { name: /Set contest points/ })).toHaveCount(0);
  });

  test('keyboard only: search, then edit a rating and close with Escape', async ({ page }) => {
    await open(page, { who: 'owner' });
    await ready(page);
    await tabTo(page, page.getByLabel('Find a student'));
    await page.keyboard.type('asha');
    await expect(page.locator('table.ratings tbody tr')).toHaveCount(1);
    const edit = page.getByRole('button', { name: 'Edit rating of Asha Rao' });
    await tabTo(page, edit);
    await page.keyboard.press('Enter');
    const dialog = page.getByRole('dialog', { name: 'Edit rating for Asha Rao' });
    await expect(dialog).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(edit).toBeFocused();
  });
});
