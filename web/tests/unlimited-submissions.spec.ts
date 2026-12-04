import { expect, test } from '@playwright/test';
import { apiError, mockApi } from './mocks/contests';

test('organiser enables unlimited submissions with a minimum wait', async ({ page }) => {
  const api = await mockApi(page, { who: 'organiser' });
  await page.goto('/admin/contests/4');
  await page.locator('#advanced summary').click();

  const unlimited = page.getByRole('checkbox', { name: 'Unlimited submissions' });
  await unlimited.check();
  await expect.poll(() => api.settingsPuts.some((body) => body.unlimited_submissions === true)).toBe(true);
  const cap = page.getByLabel('Submissions per problem');
  await expect(cap).toHaveValue('No limit');
  await expect(cap).toBeDisabled();

  const wait = page.getByLabel('Wait between submissions, seconds');
  await expect(wait).toHaveAttribute('min', '10');
  await wait.fill('5');
  await wait.blur();
  await expect(page.getByText('With unlimited submissions, set a wait of at least 10 seconds.')).toBeVisible();

  // Unchecking clears the stale min_gap_s error and saves min_gap_s = 5 cleanly.
  await unlimited.uncheck();
  await expect(page.getByText('With unlimited submissions, set a wait of at least 10 seconds.')).toHaveCount(0);
  await expect.poll(() => api.settingsPuts.some((body) => body.unlimited_submissions === false)).toBe(true);

  // Re-checking with min_gap_s = 5 highlights min_gap_s immediately without a doomed PUT.
  const putsBefore = api.settingsPuts.length;
  await unlimited.check();
  await expect(page.getByText('With unlimited submissions, set a wait of at least 10 seconds.')).toBeVisible();
  expect(api.settingsPuts.length).toBe(putsBefore);
});

test('student sees unlimited rules and a counter without a maximum', async ({ page }) => {
  await mockApi(page, { phase: 'during', unlimitedSubmissions: true, submissionCount: 3 });
  await page.goto('/contests/week-6/problems/A');
  await page.getByRole('button', { name: 'Help' }).click();
  await expect(page.getByText('You can submit as often as you like, one submission every 30 s across all problems.')).toBeVisible();
  await page.getByRole('button', { name: 'Close' }).click();
  await expect(page.locator('#ws-submit-status')).toContainText('3 submitted');
  await expect(page.locator('#ws-submit-status')).not.toContainText('of 15');
});

test('a quick submit to another problem shows the contest wait', async ({ page }) => {
  const api = await mockApi(page, { phase: 'during', unlimitedSubmissions: true });
  await page.goto('/contests/week-6/problems/A');
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  await expect.poll(() => api.submits.length).toBe(1);

  await page.route('**/api/contests/week-6/problems/B/submit', (route) =>
    apiError(route, 429, 'rate_limited', 'Submissions are limited to one every 10 seconds. Try again in 9 s.'),
  );
  await page.goto('/contests/week-6/problems/B');
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  await expect(page.locator('[data-announcer="polite"]')).toContainText('Submissions are limited to one every 10 seconds. Try again in 9 s.');
  expect(api.submits.map((body) => body.label)).toEqual(['A']);
});
