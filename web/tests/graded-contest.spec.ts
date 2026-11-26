// Graded or ungraded on the contest screens (v2.2.0, stage J1): required when
// making a contest, editable until the start and read-only after, and said to
// students before they start. The API is the in-test mock of
// tests/mocks/contests.ts. In light and dark at 375, 768, 1024 and 1440 px it
// checks there is no horizontal overflow and that axe finds nothing; the new
// controls are used from the keyboard alone.
import AxeBuilder from '@axe-core/playwright';
import { expect, test, type Page } from '@playwright/test';
import { AXE_TAGS } from './axe';
import { tabTo } from './keyboard';
import { mockApi } from './mocks/contests';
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

    test('the new contest form fits and passes axe', async ({ page }) => {
      await mockApi(page, { who: 'organiser', phase: 'upcoming' });
      await page.goto('/admin/contests');
      await page.getByRole('button', { name: 'New contest' }).click();
      await expect(page.getByRole('radiogroup', { name: 'Contest points' })).toBeVisible();
      await noOverflowOrAxe(page, 'new contest');
    });

    test('the new contest form with its error fits and passes axe', async ({ page }) => {
      await mockApi(page, { who: 'organiser', phase: 'upcoming' });
      await page.goto('/admin/contests');
      await page.getByRole('button', { name: 'New contest' }).click();
      await page.getByLabel('Title', { exact: true }).fill('Week 9');
      await page.getByRole('button', { name: 'Create contest' }).click();
      await expect(page.locator('#new-graded-error')).toBeVisible();
      await noOverflowOrAxe(page, 'new contest error');
    });

    test('the editor before the start fits and passes axe', async ({ page }) => {
      await mockApi(page, { who: 'organiser', phase: 'upcoming', graded: true });
      await page.goto('/admin/contests/4');
  await page.locator('#advanced summary').click();
      await page.locator('#advanced summary').click();
      await expect(page.getByLabel('Graded: results earn contest points.')).toBeChecked();
      await noOverflowOrAxe(page, 'editor upcoming');
    });

    test('the editor after the start is read-only and passes axe', async ({ page }) => {
      await mockApi(page, { who: 'organiser', phase: 'during', graded: true });
      await page.goto('/admin/contests/4');
  await page.locator('#advanced summary').click();
      await page.locator('#advanced summary').click();
      await expect(page.getByLabel('Graded: results earn contest points.')).toBeDisabled();
      await noOverflowOrAxe(page, 'editor started');
    });

    test('the student page before Start says graded and passes axe', async ({ page }) => {
      await mockApi(page, { phase: 'ready', graded: true });
      await page.goto('/contests/week-6');
      await expect(page.getByText('Graded: results earn contest points.')).toBeVisible();
      await noOverflowOrAxe(page, 'student graded');
    });
  });
}

test('a contest cannot be made without choosing, then is made with the choice, by keyboard', async ({ page }) => {
  const api = await mockApi(page, { who: 'organiser', phase: 'upcoming' });
  await page.goto('/admin/contests');
  await page.getByRole('button', { name: 'New contest' }).click();
  const form = page.locator('#create-contest');
  const graded = form.getByLabel('Graded: results earn contest points.');
  const ungraded = form.getByLabel('Ungraded: practice, no points.');
  await expect(graded).not.toBeChecked();
  await expect(ungraded).not.toBeChecked();
  await form.getByLabel('Title', { exact: true }).fill('Week 9');
  await page.getByRole('button', { name: 'Create contest' }).click();
  await expect(page.locator('#new-graded-error')).toHaveText('Choose graded or ungraded.');
  await expect(graded).toBeFocused();
  expect(api.creates).toHaveLength(0);
  await page.keyboard.press('ArrowDown');
  await expect(ungraded).toBeChecked();
  await tabTo(page, page.getByRole('button', { name: 'Create contest' }));
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL('/admin/contests/9');
  expect(api.creates[0]).toMatchObject({ title: 'Week 9', graded: false });
});

test('the editor changes graded before the start, from the keyboard', async ({ page }) => {
  const api = await mockApi(page, { who: 'organiser', phase: 'upcoming' });
  await page.goto('/admin/contests/4');
  await page.locator('#advanced summary').click();
  const ungraded = page.getByLabel('Ungraded: practice, no points.');
  await expect(ungraded).toBeChecked();
  await expect(page.locator('#f-graded-help')).toHaveText('You can change this until the contest starts.');
  await tabTo(page, ungraded);
  await page.keyboard.press('ArrowUp');
  await expect(page.getByLabel('Graded: results earn contest points.')).toBeChecked();
  await expect.poll(() => api.settingsPuts.some((b) => b.graded === true)).toBe(true);
});

test('from the start the choice is read-only with the reason', async ({ page }) => {
  await mockApi(page, { who: 'organiser', phase: 'during', graded: false });
  await page.goto('/admin/contests/4');
  await page.locator('#advanced summary').click();
  await expect(page.getByLabel('Ungraded: practice, no points.')).toBeDisabled();
  await expect(page.getByLabel('Ungraded: practice, no points.')).toBeChecked();
  await expect(page.locator('#f-graded-help')).toHaveText('Locked: the contest has started, so this can no longer change.');
});

test('the student page names the kind before Start, and what counts as taking part', async ({ page }) => {
  await mockApi(page, { phase: 'ready', graded: true });
  await page.goto('/contests/week-6');
  const note = page.getByText('Graded: results earn contest points.');
  await expect(note).toContainText('At least one Submit counts as taking part. Run does not.');
  await expect(note).toContainText('Points appear when the contest is over for everyone and results are shown.');
  await expect(page.getByRole('button', { name: 'I agree, start the contest' })).toBeVisible();
});

test('an ungraded contest says so before Start', async ({ page }) => {
  await mockApi(page, { phase: 'ready', graded: false });
  await page.goto('/contests/week-6');
  await expect(page.getByText('Ungraded: practice, no points.')).toBeVisible();
  await expect(page.getByText('At least one Submit counts')).toHaveCount(0);
});
