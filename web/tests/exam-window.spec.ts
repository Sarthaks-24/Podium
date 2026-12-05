// One exam window at a time (V225-18, V225-36, stage G4): the first window is
// current, a second one asks "Use this window instead" and only then takes
// over, Run and Submit carry the window id, and a duplicated tab gets its own id.
import { expect, test, type Page } from '@playwright/test';
import * as contests from './mocks/contests';

const EXAM = { exam_mode: true, exam_exit_limit: 3 };
const KEY = 'podium-exam-window:week-6';

/** The page is already in full screen, so only the window cover can show. */
async function inFullScreen(page: Page) {
  await page.addInitScript(() => {
    Object.defineProperty(Document.prototype, 'fullscreenElement', { configurable: true, get: () => document.documentElement });
    Document.prototype.hasFocus = () => true;
  });
}

async function openExam(page: Page, windowRef: { current: string }) {
  await inFullScreen(page);
  const api = await contests.mockApi(page, { phase: 'during', exam: EXAM, windowRef });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  return api;
}

const takeOver = (page: Page) => page.getByRole('button', { name: 'Use this window instead' });
const windowId = async (page: Page) => {
  await expect.poll(() => page.evaluate((k) => sessionStorage.getItem(k), KEY)).toBeTruthy();
  return page.evaluate((k) => sessionStorage.getItem(k), KEY);
};

test('a second window asks to take over, and the old window then asks the same', async ({ browser }) => {
  const context = await browser.newContext();
  const ref = { current: '' };
  const first = await context.newPage();
  await openExam(first, ref);
  await expect(first.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  await expect(takeOver(first)).toHaveCount(0);

  const second = await context.newPage();
  const api = await openExam(second, ref);
  await expect(second.getByText('This exam is now open in another window.')).toBeVisible();
  await expect(takeOver(second)).toBeFocused();
  expect(api.windowPosts.at(0)).toMatchObject({ take_over: false });

  await takeOver(second).click();
  await expect(takeOver(second)).toHaveCount(0);
  expect(api.windowPosts.at(-1)).toMatchObject({ take_over: true, window_id: await windowId(second) });

  // The first window learns it when it is shown again.
  await first.evaluate(() => window.dispatchEvent(new Event('focus')));
  await expect(first.getByText('This exam is now open in another window.')).toBeVisible();
  await context.close();
});

test('Run and Submit send the window id', async ({ page }) => {
  const ref = { current: '' };
  const api = await openExam(page, ref);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  // The mock only accepts Run once the window claim has landed.
  await expect.poll(() => ref.current).toBeTruthy();
  await page.getByRole('button', { name: 'Run', exact: true }).click();
  await expect.poll(() => api.runs.length).toBe(1);
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  await expect.poll(() => api.submits.length).toBe(1);
  const id = await windowId(page);
  expect(id).toBeTruthy();
  expect(api.windowHeaders).toEqual([id, id]);
});

test('a reload keeps the window id', async ({ page }) => {
  const ref = { current: '' };
  await openExam(page, ref);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  const id = await windowId(page);
  await page.reload();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  expect(await windowId(page)).toBe(id);
  await expect(takeOver(page)).toHaveCount(0);
});

test('a duplicated tab gets a new window id', async ({ browser }) => {
  const context = await browser.newContext();
  const ref = { current: '' };
  const first = await context.newPage();
  await openExam(first, ref);
  await expect(first.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  const id = await windowId(first);

  // A duplicated tab starts with a copy of the first tab's session storage.
  const copy = await context.newPage();
  await copy.addInitScript(([k, v]) => sessionStorage.setItem(k, v), [KEY, id!]);
  await openExam(copy, ref);
  await expect(copy.getByText('This exam is now open in another window.')).toBeVisible();
  expect(await windowId(copy)).not.toBe(id);
  expect(await windowId(first)).toBe(id);
  await context.close();
});
