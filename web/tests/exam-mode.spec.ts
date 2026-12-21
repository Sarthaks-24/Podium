// Exam mode (V225-10, stage G1b): one switch in the editor with an exit limit
// and an on-limit choice, and the rules screen a student reads before "Start
// the exam", then leaving full screen (G3): the cover, exits left, the ended screen and dev tools signs.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import * as contests from './mocks/contests';

/** Playwright cannot enter full screen: the request is simulated, with the event the browser fires. */
async function fakeFullscreen(page: Page, screenSize = { width: 1440, height: 900 }) {
  await page.addInitScript((scr) => {
    Object.defineProperty(window, 'screen', {
      configurable: true,
      value: { width: scr.width, height: scr.height, availWidth: scr.width, availHeight: scr.height },
    });
    let el: Element | null = null;
    const w = window as unknown as { fullscreenRequests: number };
    w.fullscreenRequests = 0;
    Object.defineProperty(Document.prototype, 'fullscreenElement', { configurable: true, get: () => el });
    (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen = () => {
      el = null;
      document.dispatchEvent(new Event('fullscreenchange'));
    };
    let hidden = false;
    Object.defineProperty(Document.prototype, 'hidden', { configurable: true, get: () => hidden });
    Object.defineProperty(Document.prototype, 'visibilityState', { configurable: true, get: () => (hidden ? 'hidden' : 'visible') });
    (window as unknown as { setHidden: (h: boolean) => void }).setHidden = (h: boolean) => {
      hidden = h;
      document.dispatchEvent(new Event('visibilitychange'));
    };
    let focused = true;
    Document.prototype.hasFocus = () => focused;
    (window as unknown as { setFocused: (f: boolean, dispatch?: boolean) => void }).setFocused = (f: boolean, dispatch = true) => {
      focused = f;
      if (dispatch) window.dispatchEvent(new Event(f ? 'focus' : 'blur'));
    };
    Element.prototype.requestFullscreen = () => {
      w.fullscreenRequests++;
      el = document.documentElement;
      document.dispatchEvent(new Event('fullscreenchange'));
      return Promise.resolve();
    };
  }, screenSize);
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
  for (const name of ['Full screen on start', 'Count tab switches and focus loss', 'Block paste into the editor', 'Block selecting and copying the statement']) {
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
  await expect(options.getByLabel('Side panel check')).toBeEnabled();
  await expect(options.getByLabel('Incoming flags')).toBeEnabled();
});

test('the rules screen lists the rules, and Start the exam enters full screen', async ({ page }) => {
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, { phase: 'ready', exam: { exam_mode: true, exam_exit_limit: 3 } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  const rules = page.getByRole('list', { name: 'Exam rules' });
  await expect(rules.getByRole('listitem')).toHaveText([
    'Full screen is required. Leaving it, or switching to another desktop, tab or window, is recorded.',
    'Leaving full screen more than 3 times ends your attempt.',
    'The clock keeps running while you are out of full screen.',
    'Switching to another app or window, leaving full screen, or clicking a notification counts as an exit. Turn on Do not disturb before you start.',
    'On Windows, press the Windows key and N together, then turn on Do not disturb. On a Mac, open Control Centre and turn on a Focus.',
    'Close Gemini and any other assistant panel or window before you start. A side panel left open in full screen is recorded for staff review.',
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

async function startExam(page: Page, exam: contests.Options['exam'] = { exam_mode: true, exam_exit_limit: 3 }) {
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, { phase: 'ready', exam });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  await page.getByRole('button', { name: 'Start the exam' }).click();
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/A plus B/);
  await expect(page.getByRole('status').filter({ hasText: /^Exits left: / })).toBeVisible();
  return api;
}

const leave = (page: Page) => page.evaluate(() => (window as unknown as { leaveFullscreen: () => void }).leaveFullscreen());

test('leaving full screen shows the cover and the exits left, and Return to full screen closes it', async ({ page }) => {
  const api = await startExam(page);
  await leave(page);
  const cover = page.getByRole('alertdialog', { name: 'You left full screen' });
  await expect(cover).toContainText('You left full screen. The clock is still running. Exits left: 2.');
  expect(api.exitPosts).toHaveLength(1);
  await expect(cover.getByRole('button', { name: 'Return to full screen' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(cover).toHaveCount(0);
});

const setHidden = (page: Page, h: boolean) => page.evaluate((v) => (window as unknown as { setHidden: (h: boolean) => void }).setHidden(v), h);

test('switching desktop while in full screen counts as one exit and shows the cover', async ({ page }) => {
  const api = await startExam(page);
  await setHidden(page, true);
  await setHidden(page, false);
  await expect.poll(() => api.exitPosts.length).toBe(1);
  const cover = page.getByRole('alertdialog', { name: 'You left the exam window' });
  await expect(cover).toContainText('You left the exam window. The clock is still running. Exits left: 2.');
  await expect(cover.getByRole('button', { name: 'Return to the exam' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(cover).toHaveCount(0);
  await expect(page.getByRole('status').filter({ hasText: /^Exits left: 2/ })).toBeVisible();
  await setHidden(page, true);
  await setHidden(page, false);
  await expect.poll(() => api.exitPosts.length).toBe(2);
  await expect(cover).toContainText('Exits left: 1.');
});

test('leaving full screen and hiding the page together count once', async ({ page }) => {
  const api = await startExam(page);
  await leave(page);
  await setHidden(page, true);
  await setHidden(page, false);
  await expect(page.getByRole('alertdialog', { name: 'You left full screen' })).toBeVisible();
  await page.waitForTimeout(300);
  expect(api.exitPosts).toHaveLength(1);
});

test('the fourth exit shows the ended screen', async ({ page }) => {
  await startExam(page);
  for (let i = 0; i < 4; i++) {
    await leave(page);
    if (i < 3) {
      await page.getByRole('button', { name: 'Return to full screen' }).click();
      await expect(page.getByRole('alertdialog')).toHaveCount(0);
    }
  }
  await expect(page.getByText('Your exam ended because you left full screen more than 3 times. Your code is saved. Ask the person running the exam if this was a mistake.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Return to full screen' })).toHaveCount(0);
});

test('a resent client id does not double count', async ({ page }) => {
  let first = true;
  await page.route('**/exam/exit', async (route) => {
    if (first) {
      first = false;
      await route.abort();
      return;
    }
    await route.fallback();
  });
  const api = await startExam(page);
  await leave(page);
  await expect.poll(() => api.exitPosts.length, { timeout: 15_000 }).toBe(1);
  expect(api.exitIds.size).toBe(1);
  await expect(page.getByRole('alertdialog')).toContainText('Exits left: 2.');
});

test('a blocked key sends one sign', async ({ page }) => {
  const api = await startExam(page);
  await page.keyboard.press('F12');
  await expect.poll(() => api.signs.length).toBe(1);
  expect(api.signs[0]).toMatchObject({ kind: 'devtools_key' });
});

test('exempt student works outside full screen without a cover', async ({ page }) => {
  await fakeFullscreen(page);
  await contests.mockApi(page, { who: 'student', phase: 'during', exam: { exam_mode: true, exam_exit_limit: 3 }, myExam: { exits: 0, allowed: 3, ended: false, exempt: true } });
  await page.goto('/contests/week-6');
  await expect(page.getByRole('button', { name: 'Submit', exact: true })).toBeVisible();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(page.getByText(/Exits left/)).toHaveCount(0);
});

test('reloading after an early end shows Exam ended, not other window', async ({ page }) => {
  await fakeFullscreen(page);
  await contests.mockApi(page, { who: 'student', phase: 'during', exam: { exam_mode: true, exam_exit_limit: 3 }, myExam: { exits: 4, allowed: 3, ended: true, exempt: false } });
  await page.route('**/exam/window', (route) => route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: { code: 'other_window', message: 'Other window' } }) }));
  await page.goto('/contests/week-6');
  await expect(page.getByRole('heading', { name: 'Exam ended' })).toBeVisible();
  await expect(page.getByText('This exam is now open in another window.')).toHaveCount(0);
});

test('problem shortcut keys cannot dismiss the exam cover', async ({ page }) => {
  await startExam(page);
  await leave(page);
  const cover = page.getByRole('alertdialog', { name: 'You left full screen' });
  await expect(cover).toBeVisible();
  await page.keyboard.press(']');
  await expect(cover).toBeVisible();
});

test('exam cover opens as a modal dialog that blocks Escape, Tab escape and Ctrl+Enter submit', async ({ page }) => {
  let submitted = 0;
  await page.route('**/submit', async (route) => {
    submitted++;
    await route.fallback();
  });
  await startExam(page);
  await leave(page);
  const cover = page.getByRole('alertdialog', { name: 'You left full screen' });
  await expect(cover).toBeVisible();
  await expect(cover).toHaveAttribute('open', '');
  await page.keyboard.press('Escape');
  await expect(cover).toBeVisible();
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  await page.keyboard.press('Control+Enter');
  const insideCover = await page.evaluate(() => {
    const active = document.activeElement;
    const dlg = document.querySelector('dialog.cover[open]');
    return Boolean(dlg && active && dlg.contains(active));
  });
  expect(insideCover).toBe(true);
  expect(submitted).toBe(0);
});

test('a later contest reload clears Exam ended even when SSE misses let-back', async ({ page }) => {
  const myExam = { exits: 0, allowed: 0, ended: false, exempt: false };
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, { who: 'student', phase: 'during', exam: { exam_mode: true, exam_exit_limit: 0 }, myExam });
  await page.route('**/exam/exit', (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ exits: 1, allowed: 0, ended: true }) }));
  await page.goto('/contests/week-6');
  await expect(page.getByRole('button', { name: 'Return to full screen' })).toBeVisible();
  await page.getByRole('button', { name: 'Return to full screen' }).click();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);

  await leave(page);
  await expect(page.getByRole('heading', { name: 'Exam ended' })).toBeVisible();

  // Simulate staff letting the student back in while SSE missed exam_let_back:
  // a plain contest event triggers GET /api/contests/week-6 with ended: false.
  myExam.allowed = 1;
  myExam.ended = false;
  api.stream.push({ type: 'contest', data: { slug: 'week-6' } });
  await expect(page.getByRole('heading', { name: 'Exam ended' })).toHaveCount(0, { timeout: 10_000 });
});

const setFocused = (page: Page, f: boolean, dispatch = true) =>
  page.evaluate(({ v, d }) => (window as unknown as { setFocused: (f: boolean, dispatch?: boolean) => void }).setFocused(v, d), { v: f, d: dispatch });

test('switching to a windowed app counts as one exit after grace and combined events count once', async ({ page }) => {
  await page.clock.install();
  const api = await startExam(page);
  await setFocused(page, false);
  await page.clock.runFor(350);
  await expect.poll(() => api.exitPosts.length).toBe(1);
  await setFocused(page, true);
  const cover = page.getByRole('alertdialog', { name: 'You left the exam window' });
  await expect(cover).toContainText('You left the exam window. The clock is still running. Exits left: 2.');
  await expect(cover.getByRole('button', { name: 'Return to the exam' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(cover).toHaveCount(0);

  // Blur, hide, leave full screen, then come back in reverse: one exit in total.
  await setFocused(page, false);
  await setHidden(page, true);
  await leave(page);
  await page.getByRole('button', { name: 'Return to full screen' }).click();
  await setHidden(page, false);
  await setFocused(page, true);
  await page.clock.runFor(500);
  expect(api.exitPosts).toHaveLength(2);
});

test('a brief focus flicker within 100 ms does not count as an exit', async ({ page }) => {
  await page.clock.install();
  const api = await startExam(page);
  await setFocused(page, false);
  await page.clock.runFor(100);
  await setFocused(page, true);
  await page.clock.runFor(500);
  expect(api.exitPosts).toHaveLength(0);
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
});

test('the 1 s backstop counts an exit when focus is lost without a blur event', async ({ page }) => {
  await page.clock.install();
  const api = await startExam(page);
  await setFocused(page, false, false);
  await page.clock.runFor(1_400);
  await expect.poll(() => api.exitPosts.length).toBe(1);
});

test('using Run and the editor controls does not post an exit', async ({ page }) => {
  await page.clock.install();
  const api = await startExam(page);
  await page.getByRole('button', { name: 'Run', exact: true }).click();
  await expect.poll(() => api.runs.length).toBe(1);
  await page.clock.runFor(500);
  await page.locator('.cm-content').click();
  await page.keyboard.type('x');
  await page.clock.runFor(500);
  expect(api.exitPosts).toHaveLength(0);
});

test('C3: workspace waits for the exam layer before rendering Run and Submit', async ({ page }) => {
  await fakeFullscreen(page);
  await contests.mockApi(page, { who: 'student', phase: 'during', exam: { exam_mode: true, exam_exit_limit: 3 } });
  let release!: () => void;
  const held = new Promise<void>((r) => {
    release = r;
  });
  await page.route('**/*ExamCover*', async (route) => {
    await held;
    await route.continue();
  });
  await page.goto('/contests/week-6');
  await expect(page.getByRole('status')).toHaveText('Loading the exam');
  await expect(page.getByRole('button', { name: 'Run', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Submit', exact: true })).toHaveCount(0);
  release();
  await expect(page.getByRole('button', { name: 'Return to full screen' })).toBeVisible();
});

test('C3: reloading an ended exam never shows the editor while the exam layer loads', async ({ page }) => {
  await fakeFullscreen(page);
  await contests.mockApi(page, {
    who: 'student',
    phase: 'during',
    exam: { exam_mode: true, exam_exit_limit: 3 },
    myExam: { exits: 4, allowed: 3, ended: true, exempt: false },
  });
  let release!: () => void;
  const held = new Promise<void>((r) => {
    release = r;
  });
  await page.route('**/*ExamCover*', async (route) => {
    await held;
    await route.continue();
  });
  await page.goto('/contests/week-6');
  await expect(page.getByRole('status')).toHaveText('Loading the exam');
  await expect(page.locator('.cm-content')).toHaveCount(0);
  release();
  await expect(page.getByRole('heading', { name: 'Exam ended' })).toBeVisible();
});

test('C4: exam_let_back SSE event plus refetch remounts Workspace only once', async ({ page }) => {
  const myExam = { exits: 4, allowed: 3, ended: true, exempt: false };
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, {
    who: 'student',
    phase: 'during',
    exam: { exam_mode: true, exam_exit_limit: 3 },
    myExam,
  });
  let workspaceLoads = 0;
  await page.route('**/api/contests/week-6/problems/A', async (route) => {
    if (route.request().method() === 'GET') workspaceLoads++;
    await route.fallback();
  });
  await page.goto('/contests/week-6');
  await expect(page.getByRole('heading', { name: 'Exam ended' })).toBeVisible();
  await expect.poll(() => workspaceLoads).toBe(1);

  const before = workspaceLoads;
  myExam.exits = 0;
  myExam.allowed = 1;
  myExam.ended = false;
  const refetch = page.waitForResponse((r) => new URL(r.url()).pathname === '/api/contests/week-6' && r.request().method() === 'GET');
  api.stream.push({ type: 'contest', data: { slug: 'week-6', exam_let_back: true } });
  await expect(page.getByRole('heading', { name: 'Exam ended' })).toHaveCount(0);
  await refetch;
  await page.waitForTimeout(100);
  expect(workspaceLoads).toBe(before + 1);
});

test('G4: statement text cannot be selected, dragged or right-clicked during an exam, and passes axe', async ({ page }) => {
  await startExam(page);
  const para = page.locator('.statement-wrap .statement p').filter({ hasText: 'One line with' }).first();
  await expect(para).toBeVisible();

  await para.click({ clickCount: 3 });
  const afterTriple = await page.evaluate(() => window.getSelection()?.toString() ?? '');
  expect(afterTriple).not.toContain('One line with');

  await page.keyboard.press('Control+a');
  const afterAll = await page.evaluate(() => window.getSelection()?.toString() ?? '');
  expect(afterAll).not.toContain('One line with');
  expect(afterAll).not.toContain('The sum');

  const menuRefused = await para.evaluate((el) => !el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true })));
  expect(menuRefused).toBe(true);
  const dragRefused = await para.evaluate((el) => !el.dispatchEvent(new Event('dragstart', { bubbles: true, cancelable: true })));
  expect(dragRefused).toBe(true);

  const axe = await new AxeBuilder({ page }).include('.statement-wrap').withTags(AXE_TAGS).analyze();
  expect(axe.violations).toEqual([]);
});

test('G4: statement text selects and opens context menu normally in practice after an exam', async ({ page }) => {
  await contests.mockApi(page, { who: 'student', phase: 'practice', exam: { exam_mode: true, block_copy: true } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  await page.getByRole('link', { name: 'Open problem B' }).click();
  const practicePara = page.locator('.statement-wrap .statement p').filter({ hasText: 'One line with' }).first();
  await expect(practicePara).toBeVisible();
  await practicePara.click({ clickCount: 3 });
  const inPractice = await page.evaluate(() => window.getSelection()?.toString() ?? '');
  expect(inPractice).toContain('One line with');
  const practiceMenuRefused = await practicePara.evaluate((el) => !el.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true })));
  expect(practiceMenuRefused).toBe(false);
});

test('D7: any active exam cover unmounts statement text from the DOM and restores it on return', async ({ page }) => {
  await startExam(page);
  await expect(page.locator('.statement-wrap .statement')).toContainText('Given two integers');

  await leave(page);
  await expect(page.getByRole('alertdialog', { name: 'You left full screen' })).toBeVisible();
  await expect(page.locator('.statement-wrap .statement')).toHaveCount(0);
  expect(await page.evaluate(() => document.body.innerText)).not.toContain('Given two integers');
  await expect(page.getByText('The statement is hidden until you return to the exam.')).toBeVisible();

  await page.getByRole('button', { name: 'Return to full screen' }).click();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(page.locator('.statement-wrap .statement')).toContainText('Given two integers');
});

test('D4: in flag mode (default), narrowing posts one flag with dimensions, never covers or hides statement, and counts no exit', async ({ page }) => {
  await page.clock.install();
  const api = await startExam(page);

  await page.setViewportSize({ width: 1120, height: 900 });
  await page.clock.runFor(1_100);

  await expect.poll(() => api.flagPosts.length).toBe(1);
  expect(api.flagPosts[0]).toMatchObject({ kind: 'side_panel', page_w: 1120, page_h: 900, screen_w: 1440, screen_h: 900 });
  expect(api.exitPosts).toHaveLength(0);
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(page.locator('.statement-wrap .statement')).toContainText('Given two integers');
});

test('D4 and D7: in cover mode, narrowing hides statement at 500 ms, shows panel cover and posts flag at 1,000 ms, and restores cleanly on widen', async ({ page }) => {
  await page.clock.install();
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, {
    phase: 'ready',
    exam: { exam_mode: true, exam_exit_limit: 3 },
    panelMode: 'cover',
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6');
  await page.getByRole('button', { name: 'Start the exam' }).click();
  await expect(page.locator('.statement-wrap .statement')).toContainText('Given two integers');

  // Shrink viewport width only: at 500 ms statement is unmounted, no flag, no exit, no cover yet.
  await page.setViewportSize({ width: 1120, height: 900 });
  await page.clock.runFor(500);
  await expect(page.locator('.statement-wrap .statement')).toHaveCount(0);
  expect(api.flagPosts).toHaveLength(0);
  expect(api.exitPosts).toHaveLength(0);
  await expect(page.getByRole('alertdialog')).toHaveCount(0);

  // At 1,000 ms panel cover shows, one flag posts, still no exit, no switched cover.
  await page.clock.runFor(600);
  const cover = page.getByRole('alertdialog', { name: 'Close the side panel' });
  await expect(cover).toBeVisible();
  await expect(cover).toContainText('Close the side panel beside this page to continue. The clock is still running. If no panel is open, tell the person running the exam. This may be recorded for staff review.');
  await expect.poll(() => api.flagPosts.length).toBe(1);
  expect(api.exitPosts).toHaveLength(0);
  await expect(page.getByRole('alertdialog', { name: 'You left the exam window' })).toHaveCount(0);

  const axe = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
  expect(axe.violations).toEqual([]);

  // Restoring width dismisses cover and restores statement with no second flag.
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.clock.runFor(200);
  await expect(cover).toHaveCount(0);
  await expect(page.locator('.statement-wrap .statement')).toContainText('Given two integers');
  expect(api.flagPosts).toHaveLength(1);
  expect(api.exitPosts).toHaveLength(0);
});

test('D4: entering full screen already narrowed and live panel_mode flip from cover to off drop the cover without reload', async ({ page }) => {
  await page.clock.install();
  await fakeFullscreen(page);
  const api = await contests.mockApi(page, {
    phase: 'ready',
    exam: { exam_mode: true, exam_exit_limit: 3 },
    panelMode: 'cover',
  });
  // Narrow viewport BEFORE entering full screen.
  await page.setViewportSize({ width: 1120, height: 900 });
  await page.goto('/contests/week-6');
  await page.getByRole('button', { name: 'Start the exam' }).click();
  await page.clock.runFor(1_100);
  const cover = page.getByRole('alertdialog', { name: 'Close the side panel' });
  await expect(cover).toBeVisible();
  await expect.poll(() => api.flagPosts.length).toBe(1);
  expect(api.exitPosts).toHaveLength(0);

  // Staff flips panel_mode from cover to off; SSE contest event triggers refetch and drops cover.
  api.examPage.panelMode = 'off';
  api.stream.push({ type: 'contest', data: { slug: 'week-6' } });
  await page.clock.runFor(3_500);
  await expect(cover).toHaveCount(0);
  await expect(page.locator('.statement-wrap .statement')).toContainText('Given two integers');
});

test('I5: staff Exam tab reviews pending flags, hides Edit review from organisers, allows admin edits and live Side panel check switches', async ({ page }) => {
  const initialFlags = [
    {
      id: 101,
      user_id: 7,
      name: 'Asha Rao',
      email: 'asha@college.edu',
      kind: 'side_panel',
      page_w: 1120,
      page_h: 900,
      screen_w: 1440,
      screen_h: 900,
      at: Date.now() - 60_000,
      client_at: null,
      state: 'pending' as const,
      auto: false,
      reviewed_by: null,
      reviewer_name: '',
      reviewer_email: '',
      reviewed_at: null,
      reason: '',
    },
    {
      id: 102,
      user_id: 8,
      name: 'Bilal Khan',
      email: 'bilal@college.edu',
      kind: 'side_panel',
      page_w: 1100,
      page_h: 900,
      screen_w: 1440,
      screen_h: 900,
      at: Date.now() - 120_000,
      client_at: null,
      state: 'declined' as const,
      auto: true,
      reviewed_by: null,
      reviewer_name: '',
      reviewer_email: '',
      reviewed_at: Date.now() - 120_000,
      reason: '',
    },
  ];
  const api = await contests.mockApi(page, {
    who: 'organiser',
    phase: 'during',
    exam: { exam_mode: true, exam_exit_limit: 3 },
    panelMode: 'flag',
    examFlags: initialFlags,
  });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/contests/4/exam');

  const section = page.getByRole('region', { name: 'Flags' });
  await section.locator('summary', { hasText: 'Details' }).first().click();
  await expect(section.getByText('1120 x 900 on 1440 x 900')).toBeVisible();
  await expect(section.getByText('Pending')).toBeVisible();
  await expect(section.getByText('Auto', { exact: true }).first()).toBeVisible();
  // Organiser never sees Edit review.
  await expect(section.getByRole('button', { name: /Edit review/ })).toHaveCount(0);

  // Organiser approves pending flag.
  await section.getByRole('button', { name: /Approve flag for Asha Rao/ }).click();
  const dlg = page.getByRole('dialog', { name: /Approve flag: Asha Rao/ });
  await dlg.getByLabel('Reason').fill('short');
  await dlg.getByRole('button', { name: 'Approve flag' }).click();
  await expect(dlg.getByRole('alert')).toHaveText('Enter a reason of at least 10 characters before saving.');
  await dlg.getByLabel('Reason').fill('Confirmed side panel open during invigilation');
  await dlg.getByRole('button', { name: 'Approve flag' }).click();
  await expect(dlg).toHaveCount(0);
  await expect(section.getByText('Approved (suspicious)')).toBeVisible();
  await expect(section.getByRole('button', { name: /Edit review/ })).toHaveCount(0);

  // Live Side panel check change to Block and flag via Contest controls menu.
  await page.getByRole('button', { name: 'Contest controls' }).click();
  await page.getByRole('button', { name: 'Side panel check: Flag for review' }).click();
  const panelDlg = page.getByRole('dialog', { name: 'Change side panel check' });
  await panelDlg.getByLabel('Block and flag').check();
  await panelDlg.getByLabel('Reason').fill('Turning on cover mode for exam session');
  await panelDlg.getByRole('button', { name: 'Switch to Block and flag' }).click();
  await expect(panelDlg).toHaveCount(0);
  await page.getByRole('button', { name: 'Contest controls' }).click();
  await expect(page.getByRole('button', { name: 'Side panel check: Block and flag' })).toBeVisible();
  await page.keyboard.press('Escape');

  const axe = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
  expect(axe.violations).toEqual([]);

  // Admin reloads and sees Edit review on both human-reviewed and auto-disagreed rows, and edits Asha's review to Disagree.
  api.who = 'admin';
  await page.reload();
  await expect(section.getByRole('button', { name: /Edit review/ })).toHaveCount(2);
  await section.getByRole('button', { name: /Edit review for Asha Rao/ }).click();
  const editDlg = page.getByRole('dialog', { name: /Edit review: Asha Rao/ });
  await editDlg.getByLabel('Disagree with flag').check();
  await editDlg.getByLabel('Reason').fill('Verified with invigilator that display ratio changed on dock');
  await editDlg.getByRole('button', { name: 'Edit review' }).click();
  await expect(editDlg).toHaveCount(0);
  await expect(section.getByText('Approved (suspicious)')).toHaveCount(0);
  await section.locator('summary', { hasText: 'Details' }).first().click();
  await expect(section.getByText('Verified with invigilator that display ratio changed on dock')).toBeVisible();
});

test('no Leave control renders during an exam-mode or SEB contest (V300-90)', async ({ page }) => {
  await fakeFullscreen(page);
  await contests.mockApi(page, { who: 'student', phase: 'during', exam: { exam_mode: true }, myExam: { exits: 0, allowed: 3, ended: false, exempt: true } });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6/problems/A');
  await expect(page.getByRole('button', { name: 'Standings' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Leave' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Leave' })).toHaveCount(0);

  await page.setViewportSize({ width: 375, height: 812 });
  await page.getByRole('button', { name: /^Menu/ }).click();
  await expect(page.locator('#strip-menu')).toBeVisible();
  await expect(page.locator('#strip-menu').getByText('Leave')).toHaveCount(0);

  await contests.mockApi(page, { who: 'student', phase: 'during', seb: true });
  await page.route('**/api/me', (route) => contests.json(route, 200, { ...contests.STUDENT, seb_contest_id: 4 }));
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6/problems/A');
  await expect(page.getByRole('button', { name: 'Standings' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Leave' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Leave' })).toHaveCount(0);
});

test('SEB editor merges into exam options, has no exit PIN setting, and explains master code exit (V300-90, V300-92, V300-95)', async ({ page }) => {
  await contests.mockApi(page, { who: 'organiser', phase: 'upcoming', published: false, seb: true });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/contests/4');
  await page.getByRole('heading', { name: 'Advanced' }).click();
  await expect(page.getByRole('group', { name: 'Safe Exam Browser' })).toHaveCount(0);
  const exam = page.getByRole('group', { name: 'Exam options' });
  await expect(exam).toBeVisible();
  await expect(exam.getByRole('radio', { name: 'Safe Exam Browser' })).toBeChecked();
  await expect(exam.getByLabel('Exits allowed')).toHaveCount(0);
  await expect(exam.getByText(/exit pin/i)).toHaveCount(0);
  await expect(exam.getByText(/quit icon with the master code typed by staff/)).toBeVisible();
  await expect(exam.getByRole('button', { name: 'Show master code' })).toHaveCount(0);
  await expect(exam.getByLabel('Custom master code (optional)')).toBeVisible();
  await expect(exam.getByRole('link', { name: 'Open organiser sheet' })).toBeVisible();
});
