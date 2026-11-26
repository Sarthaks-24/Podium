// Draft guard (v2.2.0 stage A): the browser's copy of a contest draft is
// keyed by the contest's id, not its slug. A student who typed in contest X
// must never see that code in a new contest that reuses X's slug. A contest
// on another slug already had its own key. The server's drafts were always
// keyed by contest id; only the device mirror leaked.
import { expect, test } from '@playwright/test';
import { mockApi } from './mocks/contests';
import { codeEditor } from './locators';

const OLD = '// typed in contest X';

async function typeInContestX(page: import('@playwright/test').Page) {
  await mockApi(page, { phase: 'during' });
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/contests/week-6/problems/A');
  const code = codeEditor(page);
  await expect(code).toBeVisible();
  await code.click();
  await page.keyboard.press('Control+End');
  await page.keyboard.type(OLD);
  await expect(code).toContainText(OLD);
  // The device mirror is written on a pause in typing.
  await expect
    .poll(() => page.evaluate((old) => Object.entries(localStorage).some(([k, v]) => k.startsWith('podium-draft:') && v.includes(old)), OLD))
    .toBe(true);
}

test('reused-slug: a new contest on the same slug opens without the old contest code', async ({ page }) => {
  await typeInContestX(page);
  // Contest X is archived and a new contest takes slug week-6, with its own
  // id and no server draft yet.
  await mockApi(page, { phase: 'during', contestId: 41 });
  await page.reload();
  const code = codeEditor(page);
  await expect(code).toBeVisible();
  await expect(code).not.toContainText(OLD);
});

test('the draft still comes back in the same contest', async ({ page }) => {
  await typeInContestX(page);
  // Same contest, and the server lost its copy: the device mirror restores it.
  await mockApi(page, { phase: 'during' });
  await page.reload();
  await expect(codeEditor(page)).toContainText(OLD);
});
