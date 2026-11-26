// Battle settings on the organiser screens (v2.2.0, stage J1): the
// "Allowed in battles" switch and topics in the problem editor, the bank's
// battles column and per-topic counts, and the note when an added problem has
// been in a battle. The API is the in-test mock of tests/mocks/problems.ts.
// For each screen state, in light and dark at 375, 768, 1024 and 1440 px, it
// checks there is no horizontal overflow and that axe finds nothing; the
// controls are then used from the keyboard alone.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import { tabTo } from './keyboard';
import { mockApi } from './mocks/problems';
import { toasts } from './locators';
import { THEMES, WIDTHS } from './audit/paths';

async function noOverflowOrAxe(page: Page, label: string) {
  for (const width of WIDTHS) {
    await page.setViewportSize({ width, height: width < 768 ? 812 : 900 });
    await page.evaluate(() => new Promise((resolve) => requestAnimationFrame(() => resolve(null))));
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(overflow, `${label}: horizontal overflow at ${width}px`).toBeLessThanOrEqual(0);
    const results = await new AxeBuilder({ page }).withTags(AXE_TAGS).analyze();
    expect(results.violations.map((v) => v.id), `${label}: axe at ${width}px`).toEqual([]);
  }
}

for (const theme of THEMES) {
  test.describe(`${theme} theme`, () => {
    test.use({ colorScheme: theme });

    test('the problem editor battle block fits and passes axe', async ({ page }) => {
      await mockApi(page);
      await page.goto('/admin/problems/1');
      await page.getByRole('tab', { name: 'Checking' }).click();
      await page.locator('#battles summary').click();
      await expect(page.getByRole('checkbox', { name: 'Allowed in battles' })).toBeVisible();
      await noOverflowOrAxe(page, 'editor');
    });

    test('the bank shows the battles column and the eligible counts', async ({ page }) => {
      const api = await mockApi(page);
      api.problems[1].battle_allowed = true;
      api.problems[1].battle_topics = ['math'];
      await page.goto('/admin/problems');
      await expect(page.locator('#battle-pool')).toContainText('Eligible for battles: 1 problem. By topic: Math 1.');
      await expect(page.getByRole('row', { name: /A plus B/ })).toContainText('Allowed: Math');
      await expect(page.getByRole('row', { name: /Interval covering/ })).toContainText('Not allowed');
      await noOverflowOrAxe(page, 'bank');
    });
  });
}

test('allowing a problem in battles works from the keyboard, with the topics', async ({ page }) => {
  const api = await mockApi(page);
  await page.goto('/admin/problems/1');
  await page.getByRole('tab', { name: 'Checking' }).click();
  await page.locator('#battles summary').click();
  const allowed = page.getByRole('checkbox', { name: 'Allowed in battles' });
  const save = page.getByRole('button', { name: 'Save battle settings' });
  await expect(save).toBeDisabled();
  await tabTo(page, allowed);
  await page.keyboard.press('Space');
  await expect(allowed).toBeChecked();
  // No topic yet: the server's sentence shows under the topics, and nothing changes.
  await tabTo(page, save);
  await page.keyboard.press('Enter');
  await expect(page.locator('#battle-topics-error')).toHaveText('Choose at least one topic before allowing the problem in battles.');
  await expect(page.getByRole('group', { name: 'Topics' })).toHaveAttribute('aria-describedby', 'battle-topics-error');
  await tabTo(page, page.getByRole('checkbox', { name: 'Math', exact: true }), { back: true });
  await page.keyboard.press('Space');
  await tabTo(page, save);
  await page.keyboard.press('Enter');
  await expect(toasts(page).getByText('Allowed in battles', { exact: true })).toBeVisible();
  expect(api.battlePuts).toEqual([
    { id: 1, body: { allowed: true, topics: [] } },
    { id: 1, body: { allowed: true, topics: ['math'] } },
  ]);
  await expect(page.locator('#battle-topics-error')).toHaveCount(0);
  await expect(save).toBeDisabled();
});

test('the folded block says where the problem stands', async ({ page }) => {
  const api = await mockApi(page);
  api.problems[1].battle_allowed = true;
  api.problems[1].battle_topics = ['math', 'arrays'];
  await page.goto('/admin/problems/1');
  await page.getByRole('tab', { name: 'Checking' }).click();
  await expect(page.locator('#battles summary')).toContainText('Allowed: Arrays, Math');
});

test('the editor says what makes a problem eligible', async ({ page }) => {
  await mockApi(page);
  await page.goto('/admin/problems/2');
  await page.getByRole('tab', { name: 'Checking' }).click();
  await page.locator('#battles summary').click();
  const help = page.locator('#battle-help');
  await expect(help).toContainText('at least one topic');
  await expect(help).toContainText('is validated');
  await expect(help).toContainText('not in a contest that is still open');
  await expect(help).toContainText('It is not validated yet.');
});

for (const [note, text] of [
  ['running', 'This problem is in a running battle. Students in that battle have seen it.'],
  ['recent', 'This problem was used in a battle in the last 30 days.'],
] as const) {
  test(`adding a problem from the bank shows the ${note} battle note`, async ({ page }) => {
    const api = await mockApi(page);
    api.battleNote = note;
    await page.goto('/admin/problems');
    await page.getByRole('checkbox', { name: 'Select A plus B' }).check();
    await page.getByLabel('Contest', { exact: true }).selectOption({ label: 'Week 8' });
    await page.getByRole('button', { name: 'Add to contest' }).click();
    await expect(page.getByRole('status').filter({ hasText: 'Added to Week 8' })).toContainText(text);
  });
}

test('no note shows when the server sends none', async ({ page }) => {
  await mockApi(page);
  await page.goto('/admin/problems');
  await page.getByRole('checkbox', { name: 'Select A plus B' }).check();
  await page.getByLabel('Contest', { exact: true }).selectOption({ label: 'Week 8' });
  await page.getByRole('button', { name: 'Add to contest' }).click();
  const added = page.getByRole('status').filter({ hasText: 'Added to Week 8' });
  await expect(added).toBeVisible();
  await expect(added).not.toContainText('battle');
});
