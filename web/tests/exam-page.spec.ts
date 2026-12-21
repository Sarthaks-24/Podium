// The Exam page (V225-10, stage G5b, v3.0.0 stage H4): unified staff exam
// dashboard with state line, Organiser sheet button, Contest controls menu,
// needs-attention strip, one Students table with filter chips, search, primary
// action + More menu, and merged Flags table.
import { expect, test, type Page } from '@playwright/test';
import * as contests from './mocks/contests';

const EXAM = { exam_mode: true, exam_exit_limit: 3 };
const REASON = 'Wifi dropped in the lab';

async function openPage(page: Page, width = 1440, extra: Partial<contests.Options> = {}) {
  const api = await contests.mockApi(page, { who: 'organiser', phase: 'during', exam: EXAM, ...extra });
  await page.setViewportSize({ width, height: 900 });
  await page.goto('/admin/contests/4/exam');
  await expect(page.getByRole('table', { name: /Exam attempts/ })).toBeVisible();
  return api;
}

const studentsTable = (page: Page) => page.getByRole('table', { name: /Exam attempts/ });
const row = (page: Page, name: string) => studentsTable(page).getByRole('row').filter({ has: page.getByRole('rowheader', { name }) });

async function chooseRowMore(page: Page, studentName: string, actionLabel: string) {
  await row(page, studentName).getByRole('button', { name: new RegExp(`^More for ${studentName}`) }).click();
  await page.getByRole('button', { name: actionLabel, exact: true }).click();
}

async function chooseContestControl(page: Page, actionLabel: string) {
  await page.getByRole('button', { name: 'Contest controls' }).click();
  await page.getByRole('button', { name: actionLabel, exact: true }).click();
}

test('the table shows each student with status, exits used of allowed, and needs-attention sorting', async ({ page }) => {
  await openPage(page);
  await expect(row(page, 'Asha Rao')).toContainText('Ended');
  await expect(row(page, 'Asha Rao')).toContainText('4 of 3');
  await expect(row(page, 'Bilal Khan')).toContainText('1 of 3');
  await expect(row(page, 'Bilal Khan')).toContainText('Left full screen recently');
  await expect(row(page, 'Divya Nair')).toContainText('Exempt');
  // Plain words only: no "signs" in staff copy.
  await expect(page.getByRole('main')).not.toContainText(/\bsigns\b/i);
});

test('Needs attention chip keeps ended students and recent exits', async ({ page }) => {
  await openPage(page);
  await page.getByRole('group', { name: 'Filter students' }).getByRole('button', { name: 'Needs attention', exact: true }).click();
  await expect(row(page, 'Asha Rao')).toBeVisible();
  await expect(row(page, 'Bilal Khan')).toBeVisible();
  await expect(row(page, 'Chen Wu')).toHaveCount(0);
  await expect(row(page, 'Divya Nair')).toHaveCount(0);
});

test('Let back in asks for a reason, then the row is back in the exam', async ({ page }) => {
  const api = await openPage(page);
  await row(page, 'Asha Rao').getByRole('button', { name: /Let back in/ }).click();
  const dialog = page.getByRole('dialog', { name: 'Let back in Asha Rao' });
  await dialog.getByRole('button', { name: 'Let back in' }).click();
  await expect(dialog.getByRole('alert')).toContainText('Write a reason of 10 to 500 characters.');
  await dialog.getByLabel('Reason').fill(REASON);
  await dialog.getByLabel('Extra minutes (optional)').fill('5');
  await dialog.getByRole('button', { name: 'Let back in' }).click();
  await expect(dialog).toHaveCount(0);
  expect(api.examPage.posts).toEqual([{ path: '7/let-back', body: { reason: REASON, extra_minutes: 5, exits: 1 } }]);
  await expect(row(page, 'Asha Rao')).not.toContainText('Ended');
  await expect(row(page, 'Asha Rao').getByRole('button', { name: /Let back in/ })).toHaveCount(0);
});

test('Reset exits and exemption live in the More menu and send a reason', async ({ page }) => {
  const api = await openPage(page);
  await chooseRowMore(page, 'Bilal Khan', 'Reset exits');
  await page.getByLabel('Reason').fill(REASON);
  await page.getByRole('dialog').getByRole('button', { name: 'Reset exits' }).click();
  await expect(row(page, 'Bilal Khan')).toContainText('0 of 3');
  await chooseRowMore(page, 'Chen Wu', 'Exempt from full screen');
  await page.getByLabel('Reason').fill(REASON);
  await page.getByRole('dialog').getByRole('button', { name: 'Exempt from full screen' }).click();
  await expect(row(page, 'Chen Wu')).toContainText('Exempt');
  await row(page, 'Chen Wu').getByRole('button', { name: /^More for Chen Wu/ }).click();
  await expect(page.getByRole('button', { name: 'Remove exemption', exact: true })).toBeVisible();
  expect(api.examPage.posts.map((p) => p.path)).toEqual(['8/reset-exits', '9/exempt']);
  expect(api.examPage.posts[1].body).toEqual({ exempt: true, reason: REASON });
});

test('Switch to record only sits in Contest controls and offers the way back', async ({ page }) => {
  const api = await openPage(page);
  await chooseContestControl(page, 'Switch to record only');
  await page.getByLabel('Reason').fill(REASON);
  await page.getByRole('dialog').getByRole('button', { name: 'Switch to record only' }).click();
  await page.getByRole('button', { name: 'Contest controls' }).click();
  await expect(page.getByRole('button', { name: 'Switch to end the attempt', exact: true })).toBeVisible();
  expect(api.examPage.posts).toEqual([{ path: 'on-limit', body: { on_limit: 'record', reason: REASON } }]);
});

test('the table reads on a phone without overflow', async ({ page }) => {
  await openPage(page, 375);
  await expect(row(page, 'Asha Rao').getByRole('button', { name: /Let back in/ })).toBeVisible();
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
  expect(overflow).toBeLessThanOrEqual(0);
});

test('H4: SEB dashboard has state line, organiser sheet, controls menu, reveal countdown, reconnect grant, and keyboard menus', async ({ page }) => {
  const api = await openPage(page, 1440, { seb: true });
  await expect(page.getByRole('link', { name: 'Organiser sheet' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Needs attention' })).toBeVisible();
  await expect(page.getByRole('table', { name: /^Flags in/ })).toBeVisible();
  await expect(page.getByText('A flag is evidence for staff, never a verdict.')).toBeVisible();

  // Run password reveal shows password, countdown, and Hide button.
  await row(page, 'Asha Rao').getByRole('button', { name: /Show run password/ }).click();
  await expect(row(page, 'Asha Rao')).toContainText('hunter-two-words');
  await expect(row(page, 'Asha Rao')).toContainText(/60 s|59 s/);
  await row(page, 'Asha Rao').getByRole('button', { name: /Hide run password/ }).click();
  await expect(row(page, 'Asha Rao')).not.toContainText('hunter-two-words');

  // Keyboard pass: open Contest controls with Enter, close with Escape returning focus.
  const controlsBtn = page.getByRole('button', { name: 'Contest controls' });
  await controlsBtn.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('button', { name: 'Turn off SEB for everyone', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(controlsBtn).toBeFocused();

  // Keyboard pass on row More menu: open with Enter, close with Escape returning focus.
  const moreBtn = row(page, 'Bilal Khan').getByRole('button', { name: /^More for Bilal Khan/ });
  await moreBtn.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('button', { name: 'Give one more reconnect', exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(moreBtn).toBeFocused();

  // Review a SEB flag from the merged Flags table.
  const flagsRegion = page.getByRole('region', { name: 'Flags' });
  await flagsRegion.getByRole('button', { name: /Disagree with flag for Bilal Khan/ }).click();
  const flagDlg = page.getByRole('dialog', { name: /Disagree with flag: Bilal Khan/ });
  await flagDlg.getByLabel('Reason').fill(REASON);
  await flagDlg.getByRole('button', { name: 'Disagree with flag' }).click();
  await expect(flagDlg).toHaveCount(0);
  expect(api.examPage.posts.at(-1)).toEqual({ path: 'seb/flags/5/review', body: { state: 'declined', reason: REASON } });

  // Turn off SEB for everyone names student count and saves with reason.
  await chooseContestControl(page, 'Turn off SEB for everyone');
  const offDialog = page.getByRole('dialog', { name: 'Turn off SEB for everyone' });
  await expect(offDialog).toContainText('4 on this list');
  await offDialog.getByLabel('Reason').fill(REASON);
  await offDialog.getByRole('button', { name: 'Turn off SEB for everyone' }).click();
  await expect(offDialog).toHaveCount(0);
  expect(api.examPage.posts.at(-1)).toEqual({ path: 'seb/turn-off', body: { off: true, reason: REASON } });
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

test('D1: exam tab appears on exam contests and not on normal contests', async ({ page }) => {
  await contests.mockApi(page, { who: 'organiser', phase: 'during', exam: EXAM });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/contests/4/console');
  const nav = page.getByRole('navigation', { name: 'Contest' });
  await expect(nav.getByRole('link', { name: 'Exam', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Exam page' })).toHaveCount(0);

  await nav.getByRole('link', { name: 'Exam', exact: true }).click();
  await expect(nav.getByRole('link', { name: 'Exam', exact: true })).toHaveAttribute('aria-current', 'page');

  await contests.mockApi(page, { who: 'organiser', phase: 'during' });
  await page.goto('/admin/contests/4/console');
  await expect(page.getByRole('navigation', { name: 'Contest' }).getByRole('link', { name: 'Exam', exact: true })).toHaveCount(0);
});

test('D2 and D3: let back, change exits allowed, refuse below used, and offer Reset exits', async ({ page }) => {
  const api = await openPage(page);
  await row(page, 'Asha Rao').getByRole('button', { name: /Let back in/ }).click();
  let dialog = page.getByRole('dialog', { name: 'Let back in Asha Rao' });
  await dialog.getByLabel('Reason').fill(REASON);
  await dialog.getByRole('button', { name: 'Let back in' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(row(page, 'Asha Rao')).toContainText('0 of 1');

  await row(page, 'Asha Rao').getByRole('button', { name: /^More for Asha Rao/ }).click();
  await expect(page.getByRole('button', { name: 'Reset exits', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Change exits allowed', exact: true }).click();
  dialog = page.getByRole('dialog', { name: 'Change exits allowed Asha Rao' });
  await dialog.getByLabel('Reason').fill(REASON);
  await dialog.getByLabel('Exits allowed').fill('3');
  await dialog.getByRole('button', { name: 'Change exits allowed' }).click();
  await expect(dialog).toHaveCount(0);
  await expect(row(page, 'Asha Rao')).toContainText('0 of 3');
  expect(api.examPage.posts.at(-1)).toEqual({ path: '7/allowance', body: { exits: 3, reason: REASON } });

  await chooseRowMore(page, 'Bilal Khan', 'Change exits allowed');
  dialog = page.getByRole('dialog', { name: 'Change exits allowed Bilal Khan' });
  await dialog.getByLabel('Reason').fill(REASON);
  await dialog.getByLabel('Exits allowed').fill('0');
  await dialog.getByRole('button', { name: 'Change exits allowed' }).click();
  await expect(dialog.getByRole('alert')).toContainText('Exits allowed must be a whole number from 1 to 20.');
});

test('H7: pre-start SEB checklist links to organiser sheet and confirms in one click', async ({ page }) => {
  const api = await openPage(page, 1440, { phase: 'upcoming', seb: true });
  const checklist = page.getByRole('region', { name: 'Before the exam starts' });
  await expect(checklist).toBeVisible();
  await expect(checklist.getByRole('link', { name: 'organiser sheet' })).toHaveAttribute('href', '/admin/contests/4/seb-sheet');
  await checklist.getByRole('button', { name: 'I have the master code' }).click();
  await expect(checklist).toContainText('Master code confirmed by arjun.mehta@college.edu');
  await expect(checklist.getByRole('button', { name: 'I have the master code' })).toHaveCount(0);
  expect(api.examPage.posts.at(-1)).toEqual({ path: 'seb/checklist', body: {} });
});
