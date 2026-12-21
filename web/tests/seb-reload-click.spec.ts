// Stage H6 regression tests (F5): after making a run password and reloading,
// controls must stay attached across per-second ticks and SSE reloads, and
// SEBRunPanel must wait for its initial /seb/run answer so it does not render
// a premature form that shifts out from under a click when /seb/run arrives.
import { expect, test } from '@playwright/test';
import * as contests from './mocks/contests';

test('ticker ticks and SSE reloads never detach or drop clicks after reload', async ({ page }) => {
  const api = await contests.mockApi(page, { who: 'student', phase: 'ready', seb: true });
  let runState: Record<string, unknown> | null = null;
  let postCount = 0;
  let contestGets = 0;

  page.on('response', (res) => {
    if (res.request().method() === 'GET' && new URL(res.url()).pathname === '/api/contests/week-6') {
      contestGets++;
    }
  });

  await page.route('**/api/contests/week-6/seb/run', (route) =>
    contests.json(route, 200, { run: runState, reconnects_used: 0, reconnect_limit: 2, signed_in: false }),
  );
  await page.route('**/api/contests/week-6/seb/run-password', (route) => {
    postCount++;
    runState = { made_at: Date.now(), file_token: `tok-${postCount}`, file_token_expires_at: Date.now() + 600_000 };
    return contests.json(route, 201, runState);
  });

  await page.goto('/contests/week-6');
  await page.getByLabel('Run password').fill('first-password-1');
  await page.getByRole('button', { name: 'Make run password' }).click();
  await expect(page.getByRole('link', { name: 'Open in Safe Exam Browser' })).toBeVisible();
  expect(postCount).toBe(1);

  await page.reload();
  await expect(page.getByRole('link', { name: 'Open in Safe Exam Browser' })).toBeVisible();

  await page.evaluate(() => {
    const w = window as unknown as Record<string, unknown>;
    w.__submitBtn = document.querySelector('form.make button[type="submit"]');
    w.__openLink = document.querySelector('a[href^="sebs://"]');
    w.__helpBtn = document.querySelector('button.help-link');
  });

  const before = contestGets;
  const timerBefore = await page.getByRole('timer').textContent();
  api.stream.push({ type: 'contest', data: { contest: 'week-6' } });
  api.stream.push({ type: 'announcement', data: { contest: 'week-6' } });
  api.stream.push({ type: 'seb_waiver', data: { contest: 'week-6', scope: 'contest' } });
  await expect.poll(() => contestGets, { timeout: 6000 }).toBeGreaterThan(before);
  await expect.poll(() => page.getByRole('timer').textContent(), { timeout: 3000 }).not.toBe(timerBefore);

  const sameNodes = await page.evaluate(() => {
    const w = window as unknown as Record<string, unknown>;
    return {
      submitSame: w.__submitBtn === document.querySelector('form.make button[type="submit"]'),
      linkSame: w.__openLink === document.querySelector('a[href^="sebs://"]'),
      helpSame: w.__helpBtn === document.querySelector('button.help-link'),
    };
  });
  expect(sameNodes).toEqual({ submitSame: true, linkSame: true, helpSame: true });

  await page.getByLabel('Run password').fill('second-password-2');
  await page.getByRole('button', { name: 'Make a new run password' }).click();
  await expect.poll(() => postCount).toBe(2);

  await page.getByRole('button', { name: /Read the rules/ }).click();
  await expect(page.getByRole('dialog')).toBeVisible();
});

test('reloading with a slow /seb/run response waits before rendering the form so the first click is not shifted away', async ({ page }) => {
  await contests.mockApi(page, { who: 'student', phase: 'ready', seb: true });
  let releaseRun!: () => void;
  let gateRun = true;
  const runState = { made_at: Date.now() - 5000, file_token: 'tok-existing', file_token_expires_at: Date.now() + 600_000 };

  await page.route('**/api/contests/week-6/seb/run', async (route) => {
    if (gateRun) {
      await new Promise<void>((r) => {
        releaseRun = r;
      });
    }
    return contests.json(route, 200, { run: runState, reconnects_used: 0, reconnect_limit: 2, signed_in: false });
  });

  let postCount = 0;
  await page.route('**/api/contests/week-6/seb/run-password', (route) => {
    postCount++;
    return contests.json(route, 201, { made_at: Date.now(), file_token: `tok-new-${postCount}`, file_token_expires_at: Date.now() + 600_000 });
  });

  await page.goto('/contests/week-6');
  await expect(page.getByRole('heading', { name: 'Open in Safe Exam Browser' })).toBeVisible();
  await expect(page.locator('#seb-run-password')).toHaveCount(0);

  gateRun = false;
  releaseRun();

  await expect(page.getByRole('link', { name: 'Open in Safe Exam Browser' })).toBeVisible();
  await page.getByLabel('Run password').fill('reload-pass-1');
  const btn = page.getByRole('button', { name: 'Make a new run password' });
  await btn.scrollIntoViewIfNeeded();
  const box = (await btn.boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await page.mouse.down();
  await page.waitForTimeout(100);
  await page.mouse.up();
  await expect.poll(() => postCount).toBe(1);
});
