// Exam mode (V225-10, stage G1b): one switch in the editor with an exit limit
// and an on-limit choice, and the rules screen a student reads before "Start
// the exam". Leaving full screen and the cover screens come in later tasks.
import { expect, test, type Page } from '@playwright/test';
import * as contests from './mocks/contests';

/** Playwright cannot enter full screen: the request is simulated, with the event the browser fires. */
async function fakeFullscreen(page: Page) {
  await page.addInitScript(() => {
    let el: Element | null = null;
    const w = window as unknown as { fullscreenRequests: number };
    w.fullscreenRequests = 0;
    Object.defineProperty(Document.prototype, 'fullscreenElement', { configurable: true, get: () => el });
    Element.prototype.requestFullscreen = () => {
      w.fullscreenRequests++;
      el = document.documentElement;
      document.dispatchEvent(new Event('fullscreenchange'));
      return Promise.resolve();
    };
  });
}

test('exam mode ticks the four options and disables them, with the limit and on-limit choice', async ({ page }) => {
  const api = await contests.mockApi(page, { who: 'organiser', phase: 'upcoming', published: false });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/contests/4');
  await page.getByRole('heading', { name: 'Advanced' }).click();
  const options = page.getByRole('group', { name: 'Exam options' });
  const mode = options.getByRole('checkbox', { name: 'Exam mode' });
  await expect(mode).not.toBeChecked();
  await expect(options.getByLabel('Exits allowed')).toHaveCount(0);
  await expect(options.getByRole('checkbox', { name: 'Block paste into the editor' })).toBeEnabled();

  await mode.check();
  await expect.poll(() => api.settingsPuts.at(-1)).toEqual({ exam_mode: true });
  for (const name of ['Full screen on start', 'Count tab switches and focus loss', 'Block paste into the editor', 'Block copy out of the statement']) {
    const box = options.getByRole('checkbox', { name });
    await expect(box).toBeChecked();
    await expect(box).toBeDisabled();
  }
  await expect(options.getByText('Set by exam mode')).toHaveCount(4);

  await options.getByLabel('Exits allowed').fill('5');
  await options.getByLabel('Exits allowed').blur();
  await expect.poll(() => api.settingsPuts.at(-1)).toEqual({ exam_exit_limit: 5 });
  await options.getByLabel('When the limit is passed').selectOption('record');
  await expect.poll(() => api.settingsPuts.at(-1)).toEqual({ exam_on_limit: 'record' });
});

test('an exit limit above 20 is not saved', async ({ page }) => {
  const api = await contests.mockApi(page, { who: 'organiser', phase: 'upcoming', published: false, exam: { exam_mode: true } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/contests/4');
  await page.getByRole('heading', { name: 'Advanced' }).click();
  const limit = page.getByRole('group', { name: 'Exam options' }).getByLabel('Exits allowed');
  await limit.fill('21');
  await limit.blur();
  await expect(page.getByText('Set a limit from 0 to 20.')).toBeVisible();
  expect(api.settingsPuts).toEqual([]);
});

test('after the start, exam mode and the limit are locked and the on-limit choice stays open', async ({ page }) => {
  await contests.mockApi(page, { who: 'organiser', phase: 'during', exam: { exam_mode: true } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/contests/4');
  await page.getByRole('heading', { name: 'Advanced' }).click();
  const options = page.getByRole('group', { name: 'Exam options' });
  await expect(options.getByRole('checkbox', { name: 'Exam mode' })).toBeDisabled();
  await expect(options.getByLabel('Exits allowed')).toBeDisabled();
  await expect(options.getByLabel('When the limit is passed')).toBeEnabled();
});

test('the rules screen lists the rules, and Start the exam enters full screen', async ({ page }) => {
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, { phase: 'ready', exam: { exam_mode: true, exam_exit_limit: 3 } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  const rules = page.getByRole('list', { name: 'Exam rules' });
  await expect(rules.getByRole('listitem')).toHaveText([
    'Full screen is required. Leaving it is recorded.',
    'Leaving full screen more than 3 times ends your attempt.',
    'The clock keeps running while you are out of full screen.',
    'Pasting is blocked.',
    'Using AI or help from other people is not allowed.',
    'The contest rules and honour code below apply.',
  ]);
  await expect(page.getByRole('button', { name: /start the contest/i })).toHaveCount(0);
  await page.getByRole('button', { name: 'Start the exam' }).click();
  await expect.poll(() => api.starts).toBe(1);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  expect(await page.evaluate(() => (window as unknown as { fullscreenRequests: number }).fullscreenRequests)).toBe(1);
});

test('with exits only recorded, the rules say so', async ({ page }) => {
  await contests.mockApi(page, { phase: 'ready', exam: { exam_mode: true, exam_on_limit: 'record' } });
  await page.setViewportSize({ width: 375, height: 800 });
  await page.goto('/contests/week-6');
  const rules = page.getByRole('list', { name: 'Exam rules' });
  await expect(rules.getByRole('listitem').nth(1)).toHaveText('Exits are recorded. Nothing ends your attempt.');
});

test('with exam mode off, the start button and the page are unchanged', async ({ page }) => {
  await contests.mockApi(page, { phase: 'ready' });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  await expect(page.getByRole('button', { name: /start the contest/i })).toBeVisible();
  await expect(page.getByRole('list', { name: 'Exam rules' })).toHaveCount(0);
});
