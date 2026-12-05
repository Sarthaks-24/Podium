// The Exam page (V225-10, stage G5b): who left full screen, who was ended, and
// the actions staff take: let back in, reset exits, exempt, record only. The
// last test is the student side: the ended screen gives way to the contest when
// the server says staff let that student back in.
import { expect, test, type Page } from '@playwright/test';
import * as contests from './mocks/contests';

const EXAM = { exam_mode: true, exam_exit_limit: 3 };
const REASON = 'Wifi dropped in the lab';

async function openPage(page: Page, width = 1440) {
  const api = await contests.mockApi(page, { who: 'organiser', phase: 'during', exam: EXAM });
  await page.setViewportSize({ width, height: 900 });
  await page.goto('/admin/contests/4/exam');
  await expect(page.getByRole('table', { name: /Exam attempts/ })).toBeVisible();
  return api;
}

const row = (page: Page, name: string) => page.getByRole('row').filter({ has: page.getByRole('rowheader', { name }) });

test('the table shows each student with exits used of allowed, signs and the ended time', async ({ page }) => {
  await openPage(page);
  await expect(row(page, 'Asha Rao')).toContainText('Ended early');
  await expect(row(page, 'Asha Rao')).toContainText('4 of 3');
  await expect(row(page, 'Bilal Khan')).toContainText('1 of 3');
  await expect(row(page, 'Bilal Khan')).toContainText('2 signs');
  await expect(row(page, 'Divya Nair')).toContainText('Exempt');
});

test('Needs attention keeps ended students, recent exits and signs', async ({ page }) => {
  await openPage(page);
  await page.getByRole('checkbox', { name: 'Needs attention' }).check();
  await expect(row(page, 'Asha Rao')).toBeVisible();
  await expect(row(page, 'Bilal Khan')).toBeVisible();
  await expect(row(page, 'Chen Wu')).toHaveCount(0);
  await expect(row(page, 'Divya Nair')).toHaveCount(0);
});

test('Let back in asks for a reason, then the row is back in the exam', async ({ page }) => {
  const api = await openPage(page);
  await row(page, 'Asha Rao').getByRole('button', { name: 'Let back in' }).click();
  const dialog = page.getByRole('dialog', { name: 'Let back in Asha Rao' });
  await dialog.getByRole('button', { name: 'Let back in' }).click();
  await expect(dialog.getByRole('alert')).toContainText('Write a reason of 10 to 500 characters.');
  await dialog.getByLabel('Reason').fill(REASON);
  await dialog.getByLabel('Extra minutes (optional)').fill('5');
  await dialog.getByRole('button', { name: 'Let back in' }).click();
  await expect(dialog).toHaveCount(0);
  expect(api.examPage.posts).toEqual([{ path: '7/let-back', body: { reason: REASON, extra_minutes: 5 } }]);
  await expect(row(page, 'Asha Rao')).not.toContainText('Ended early');
  await expect(row(page, 'Asha Rao').getByRole('button', { name: 'Let back in' })).toHaveCount(0);
});

test('Reset exits and exemption send a reason', async ({ page }) => {
  const api = await openPage(page);
  await row(page, 'Bilal Khan').getByRole('button', { name: 'Reset exits' }).click();
  await page.getByLabel('Reason').fill(REASON);
  await page.getByRole('dialog').getByRole('button', { name: 'Reset exits' }).click();
  await expect(row(page, 'Bilal Khan')).toContainText('0 of 3');
  await row(page, 'Chen Wu').getByRole('button', { name: 'Exempt from full screen' }).click();
  await page.getByLabel('Reason').fill(REASON);
  await page.getByRole('dialog').getByRole('button', { name: 'Exempt from full screen' }).click();
  await expect(row(page, 'Chen Wu')).toContainText('Exempt');
  await expect(row(page, 'Chen Wu').getByRole('button', { name: 'Remove exemption' })).toBeVisible();
  expect(api.examPage.posts.map((p) => p.path)).toEqual(['8/reset-exits', '9/exempt']);
  expect(api.examPage.posts[1].body).toEqual({ exempt: true, reason: REASON });
});

test('Switch to record only changes the contest and the button offers the way back', async ({ page }) => {
  const api = await openPage(page);
  await page.getByRole('button', { name: 'Switch to record only' }).click();
  await page.getByLabel('Reason').fill(REASON);
  await page.getByRole('dialog').getByRole('button', { name: 'Switch to record only' }).click();
  await expect(page.getByRole('button', { name: 'Switch to end the attempt' })).toBeVisible();
  expect(api.examPage.posts).toEqual([{ path: 'on-limit', body: { on_limit: 'record', reason: REASON } }]);
});

test('the table reads on a phone', async ({ page }) => {
  await openPage(page, 375);
  await expect(row(page, 'Asha Rao').getByRole('button', { name: 'Let back in' })).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});

test('a let back refreshes the ended screen into the contest', async ({ page }) => {
  await page.addInitScript(() => {
    let el: Element | null = null;
    Object.defineProperty(Document.prototype, 'fullscreenElement', { configurable: true, get: () => el });
    Document.prototype.hasFocus = () => true;
    (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen = () => {
      el = null;
      document.dispatchEvent(new Event('fullscreenchange'));
    };
    Element.prototype.requestFullscreen = () => {
      el = document.documentElement;
      document.dispatchEvent(new Event('fullscreenchange'));
      return Promise.resolve();
    };
  });
  const api = await contests.mockApi(page, { phase: 'ready', exam: { exam_mode: true, exam_exit_limit: 0 } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  await page.getByRole('button', { name: 'Start the exam' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  await expect(page.getByRole('status').filter({ hasText: /^Exits left: / })).toBeVisible();
  await page.evaluate(() => (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen());
  const ended = page.getByText(/Your exam ended because you left full screen/);
  await expect(ended).toBeVisible();
  api.stream.push({ type: 'contest', data: { contest: 'week-6', exam_let_back: true } });
  await expect(ended).toHaveCount(0);
  await expect(page.getByRole('alertdialog', { name: 'You left full screen' })).toContainText('Exits left: 1.');
});
