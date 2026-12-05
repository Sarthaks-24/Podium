// The Bans tab of the Dashboard (v2.2.5, stage F3a) against the in-memory
// routes of tests/mocks/bans.ts: an admin bans, sees the ban listed, and lifts
// it; reasons are required; the server's refusals show; the tab is a lazy
// chunk and works by keyboard. Sweeps at 375, 768, 1024 and 1440 px, light
// and dark, check overflow, one h1 and axe. F3b adds the organiser's ban
// control in the contest console and the student's message.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import { install } from './mocks/bans';
import { mockApi } from './mocks/contests';
import { THEMES, WIDTHS } from './audit/paths';

async function open(page: Page, who: 'admin' | 'owner' = 'admin', path = '/admin/dashboard?tab=bans') {
  const state = await install(page, { who });
  await page.goto(path);
  return state;
}

const ready = (page: Page) => expect(page.getByRole('heading', { name: 'Bans', exact: true })).toBeVisible();
const banRow = (page: Page, email: string) => page.locator('table.bans tbody tr').filter({ hasText: email });

for (const theme of THEMES) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme });
    for (const width of WIDTHS) {
      test(`sweep at ${width}`, async ({ page }) => {
        await page.setViewportSize({ width, height: 900 });
        await open(page);
        await ready(page);
        await page.evaluate(() => document.fonts.ready);
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
        await expect(page.locator('h1')).toHaveCount(1);
        const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
        expect(results.violations).toEqual([]);
      });
    }
  });
}

test.describe('bans tab', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test('lists active bans by default, with a filter for scope and for lifted ones', async ({ page }) => {
    await open(page);
    await ready(page);
    await expect(banRow(page, 'kabir@college.edu')).toContainText('Battles');
    await expect(banRow(page, 'kabir@college.edu')).toContainText('Spamming waiting rooms');
    await expect(banRow(page, 'meera@college.edu')).toHaveCount(0);
    await page.getByLabel('Show lifted and ended bans').check();
    await expect(banRow(page, 'meera@college.edu')).toContainText('Lifted');
    await expect(banRow(page, 'meera@college.edu')).toContainText('Week 7 contest');
    await page.locator('#bans-scope').selectOption('site');
    await expect(page.getByText('No bans match.')).toBeVisible();
  });

  test('an admin bans with a reason and an end date, then lifts the ban', async ({ page }) => {
    const state = await open(page);
    await ready(page);
    await page.getByRole('button', { name: 'Ban', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Ban a person' });
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Enter the email address of the person.');
    await dialog.getByLabel('Email address').fill('asha@college.edu');
    await dialog.getByLabel('Scope', { exact: true }).selectOption('site');
    await dialog.getByLabel('Reason').fill('short');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Write a reason of 10 to 500 characters.');
    await dialog.getByLabel('Reason').fill('Used a second account in a contest');
    await dialog.getByLabel('Ends on (optional)').fill('2099-01-02T10:30');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog).toBeHidden();
    const sent = state.calls.find((c) => c.method === 'POST' && c.path === '/api/admin/bans')!.body as Record<string, unknown>;
    expect(sent).toMatchObject({ email: 'asha@college.edu', scope: 'site', reason: 'Used a second account in a contest' });
    // Browser runs in Asia/Kolkata (playwright.config.ts), so compare against IST regardless of runner TZ.
    expect(sent.until).toBe(Date.parse('2099-01-02T10:30:00+05:30'));
    await expect(banRow(page, 'asha@college.edu')).toContainText('Site');

    await page.getByRole('button', { name: 'Lift ban of asha@college.edu' }).click();
    const lift = page.getByRole('dialog', { name: 'Lift ban of asha@college.edu' });
    await lift.getByRole('button', { name: 'Lift ban', exact: true }).click();
    await expect(lift.getByRole('alert')).toHaveText('Write a reason of 10 to 500 characters.');
    await lift.getByLabel('Reason').fill('Appeal accepted by the dean');
    await lift.getByRole('button', { name: 'Lift ban', exact: true }).click();
    await expect(lift).toBeHidden();
    expect(state.calls).toContainEqual({ method: 'POST', path: '/api/admin/bans/3/lift', body: { reason: 'Appeal accepted by the dean' } });
    await expect(banRow(page, 'asha@college.edu')).toHaveCount(0);
  });

  test('a contest ban names a contest, and the server refusals show', async ({ page }) => {
    const state = await open(page);
    await ready(page);
    await page.getByRole('button', { name: 'Ban', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Ban a person' });
    await dialog.getByLabel('Email address').fill('nobody@college.edu');
    await dialog.getByLabel('Reason').fill('Copied code in the round');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('There is no account for that email address.');
    await dialog.getByLabel('Email address').fill('kabir@college.edu');
    await dialog.getByLabel('Scope', { exact: true }).selectOption('battles');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('That person already has a ban of this kind.');
    await dialog.getByLabel('Scope', { exact: true }).selectOption('contest');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Choose the contest for a contest ban.');
    await dialog.getByLabel('Contest', { exact: true }).selectOption({ label: 'Week 7 contest' });
    await dialog.getByLabel('Email address').fill('asha@college.edu');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog).toBeHidden();
    expect(state.calls.at(-1)!.body).toMatchObject({ scope: 'contest', contest_id: 4 });
  });

  test('the Ratings link opens the Ban dialog filled in', async ({ page }) => {
    await open(page, 'admin', '/admin/dashboard?tab=bans&scope=battles&ban=asha%40college.edu');
    const dialog = page.getByRole('dialog', { name: 'Ban a person' });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByLabel('Email address')).toHaveValue('asha@college.edu');
    await expect(dialog.getByLabel('Scope', { exact: true })).toHaveValue('battles');
  });

  test('works by keyboard: Escape closes the dialog and focus returns to Ban', async ({ page }) => {
    await open(page);
    await ready(page);
    const ban = page.getByRole('button', { name: 'Ban', exact: true });
    await ban.focus();
    await page.keyboard.press('Enter');
    await expect(page.getByRole('dialog', { name: 'Ban a person' })).toBeVisible();
    await page.keyboard.press('Escape');
    await expect(page.getByRole('dialog', { name: 'Ban a person' })).toBeHidden();
    await expect(ban).toBeFocused();
  });

  test('the tab is a lazy chunk: nothing of it loads before it opens', async ({ page }) => {
    const chunks: string[] = [];
    page.on('request', (r) => {
      if (/Bans/.test(r.url())) chunks.push(r.url());
    });
    await open(page, 'admin', '/admin/dashboard');
    await expect(page.getByRole('tab', { name: 'Bans' })).toBeVisible();
    expect(chunks).toEqual([]);
    await page.getByRole('tab', { name: 'Bans' }).click();
    await ready(page);
  });
});

test.describe('F3b: the console and the student', () => {
  test('an organiser bans a student from their own contest only', async ({ page }) => {
    await mockApi(page, { who: 'organiser', phase: 'during', rowEmails: true });
    const sent: unknown[] = [];
    await page.route('**/api/admin/bans', async (route) => {
      sent.push(route.request().postDataJSON());
      await route.fulfill({ status: 201, contentType: 'application/json', body: '{}' });
    });
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/admin/contests/4/console');
    await page.getByRole('group', { name: 'Contest actions' }).getByRole('button', { name: 'Ban a student' }).click();
    const dialog = page.getByRole('dialog', { name: 'Ban a student from this contest' });
    // The dialog has no scope choice: the ban is always for this contest.
    await expect(dialog.getByLabel('Scope')).toHaveCount(0);
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Choose a student.');
    await dialog.locator('#cban-user').selectOption({ label: 'Asha Rao, student7@college.edu' });
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog.getByRole('alert')).toHaveText('Write a reason of 10 to 500 characters.');
    await dialog.getByLabel('Reason').fill('Shared code during the round');
    await dialog.getByRole('button', { name: 'Ban', exact: true }).click();
    await expect(dialog).toBeHidden();
    expect(sent).toEqual([{ email: 'student7@college.edu', scope: 'contest', contest_id: 4, reason: 'Shared code during the round' }]);
  });

  test('a student mid-contest sees the ban message, without a reason', async ({ page }) => {
    const api = await mockApi(page, { who: 'student', phase: 'during' });
    await page.goto('/contests/week-6');
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    api.ban = { scope: 'contest', until: null };
    api.stream.push({ type: 'contest', data: { contest: 4 } });
    const main = page.getByRole('main');
    await expect(main).toContainText("You can't take part in Week 6 contest until the organiser lifts the ban.");
    await expect(main).not.toContainText('Shared code');
  });

  test('a contests ban names the end in the browser time zone', async ({ page }) => {
    await mockApi(page, { who: 'student', phase: 'during', ban: { scope: 'contests', until: Date.now() + 3 * 86_400_000 } });
    await page.goto('/contests/week-6');
    await expect(page.getByRole('main')).toContainText(/You can.t take part in contests until \d{1,2} \w{3} \d{4} \d\d:\d\d\./);
  });

  test('a banned student sees the message on first load', async ({ page }) => {
    await mockApi(page, { who: 'student', phase: 'during', ban: { scope: 'contest', until: null } });
    await page.goto('/contests/week-6');
    await expect(page.getByRole('main')).toContainText("You can't take part in Week 6 contest until the organiser lifts the ban.");
  });

  test('E3: a timed battles ban shows its end date on /battles', async ({ page }) => {
    const until = Date.now() + 2 * 86_400_000;
    await mockApi(page, { who: 'student', phase: 'during' });
    await page.route('**/api/me', (route) =>
      route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ id: 7, email: 'student7@college.edu', name: 'Asha Rao', role: 'student', battles_on: true }),
      }),
    );
    await page.route('**/api/battles/me/name', (route) =>
      route.fulfill({
        status: 403,
        contentType: 'application/json',
        body: JSON.stringify({ error: { code: 'battle_blocked', message: 'Blocked', ban: { scope: 'battles', until } } }),
      }),
    );
    await page.route('**/api/battles/me', (route) => route.fulfill({ status: 404, contentType: 'application/json', body: '{}' }));
    await page.route('**/api/battles/leaderboard', (route) => route.fulfill({ status: 404, contentType: 'application/json', body: '{}' }));
    await page.goto('/battles');
    await expect(page.getByRole('main')).toContainText(/You can.t play battles until \d{1,2} \w{3} \d{4} \d\d:\d\d\./);
  });

  test('E4 and E5: Lift ban shows scope-specific copy and disables Close while pending', async ({ page }) => {
    await open(page);
    await ready(page);
    let release!: () => void;
    const held = new Promise<void>((r) => {
      release = r;
    });
    await page.route('**/api/admin/bans/*/lift', async (route) => {
      await held;
      await route.fulfill({ status: 204 });
    });
    await page.getByRole('button', { name: 'Lift ban of kabir@college.edu' }).click();
    const dialog = page.getByRole('dialog', { name: 'Lift ban of kabir@college.edu' });
    await expect(dialog).toContainText('The battles ban ends now and the person can join battles again.');
    await dialog.getByLabel('Reason').fill('Confirmed this was a mistake');
    await dialog.getByRole('button', { name: 'Lift ban', exact: true }).click();
    await expect(dialog.getByRole('button', { name: /^Close/ })).toBeDisabled();
    release();
    await expect(dialog).toBeHidden();
  });
});
