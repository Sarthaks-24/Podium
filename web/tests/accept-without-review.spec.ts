import { expect, test } from '@playwright/test';
import { json, mockApi, problemFixtures, summaryOf, T0 } from './mocks/problems';

test('accepts eligible AI drafts with a reason, shows refusals and updates the badge', async ({ page }) => {
  await mockApi(page);
  await page.route('**/api/me', (route) => json(route, 200, { id: 1, email: 'admin@example.com', name: 'Admin', avatar_url: '', role: 'admin', theme: '', verdicts: 'standard' }));
  await page.route('**/api/admin/problems/1', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return json(route, 200, {
      ...problemFixtures()[1],
      tags: ['AI draft'],
      origin: 'ai',
      accepted: true,
      acceptance: { by_email: 'reviewer@example.com', at: T0, reason: 'Reviewed generated tests', live: true },
    });
  });
  let withdrawReason = '';
  await page.route('**/api/admin/problems/1/accept/withdraw', (route) => {
    const body = route.request().postDataJSON() as { reason: string };
    withdrawReason = body.reason;
    return route.fulfill({ status: 204 });
  });

  const problems = [1, 2].map((id) => summaryOf({
    ...problemFixtures()[id],
    tags: ['AI draft'],
    origin: 'ai',
    validated: true,
    validated_at: T0,
    accepted: false,
  }));
  let acceptedIds: number[] = [];
  let acceptRequests = 0;
  await page.route('**/api/admin/problems', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return json(route, 200, { problems: problems.map((p) => ({ ...p, accepted: acceptedIds.includes(Number(p.id)) })) });
  });
  await page.route('**/api/admin/problems/accept', (route) => {
    acceptRequests++;
    const body = route.request().postDataJSON() as { ids: number[]; reason: string };
    if (body.reason.trim().length < 10) return json(route, 422, { error: { code: 'reason', message: 'Use a reason between 10 and 500 characters.', fields: { reason: 'Use a reason between 10 and 500 characters.' } } });
    acceptedIds = [1];
    return json(route, 200, { accepted: [1], refused: [{ id: 2, code: 'being_checked' }] });
  });
  await page.goto('/admin/problems');

  await expect(page.getByRole('checkbox', { name: 'Select A plus B' })).toBeVisible();
  await expect(page.getByRole('checkbox', { name: 'Select Interval covering' })).toBeVisible();
  await page.getByRole('checkbox', { name: 'Select A plus B' }).check();
  await page.getByRole('checkbox', { name: 'Select Interval covering' }).check();
  await page.getByRole('button', { name: 'Accept without review' }).click();

  const dialog = page.getByRole('dialog', { name: 'Accept AI drafts without review' });
  await dialog.getByLabel('Reason').fill('too short');
  await dialog.getByRole('button', { name: 'Accept without review' }).click();
  await expect(dialog.getByText('Enter a reason with at least 10 characters.')).toBeVisible();
  expect(acceptRequests).toBe(0);

  await dialog.getByLabel('Reason').fill('Reviewed generated tests');
  await dialog.getByRole('button', { name: 'Accept without review' }).click();
  expect(acceptRequests).toBe(1);
  await expect(dialog.getByText('Accepted', { exact: true })).toBeVisible();
  await expect(dialog.getByText('A plus B', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Refused', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Interval covering: Problem is being checked.', { exact: true })).toBeVisible();
  await expect(page.getByText('AI draft, accepted without review')).toBeVisible();

  await page.goto('/admin/problems/1');
  await expect(page.getByText('The AI assistant wrote this draft. Read the statement, the solutions and the tests before you use it. Students see it only after it is validated and either reviewed or accepted without review, in a contest or in battles. The AI draft tag goes when you change and save the statement or a solution.', { exact: true })).toBeVisible();
  await expect(page.getByText('reviewer@example.com')).toBeVisible();
  // Browser runs in Asia/Kolkata (playwright.config.ts); T0 (2026-10-16T20:39:52.359Z) is 17 Oct 2026 02:09 IST.
  await expect(page.locator('.acceptance-note time')).toHaveText('17 Oct 2026 02:09');
  await expect(page.getByText('Reviewed generated tests')).toBeVisible();

  await page.getByRole('button', { name: 'Withdraw acceptance' }).click();
  const withdrawDialog = page.getByRole('dialog', { name: 'Withdraw acceptance' });
  await withdrawDialog.getByLabel('Reason').fill('too short');
  await withdrawDialog.getByRole('button', { name: 'Withdraw acceptance' }).click();
  await expect(withdrawDialog.getByText('Enter a reason with at least 10 characters.')).toBeVisible();
  expect(withdrawReason).toBe('');
  await withdrawDialog.getByLabel('Reason').fill('The draft needs another review');
  await withdrawDialog.getByRole('button', { name: 'Withdraw acceptance' }).click();
  await expect(withdrawDialog).toBeHidden();
  expect(withdrawReason).toBe('The draft needs another review');
  await expect(page.getByRole('button', { name: 'Withdraw acceptance' })).toHaveCount(0);
});

test('shows the accepted AI draft badge in the contest editor problem list', async ({ page }) => {
  const state = await mockApi(page);
  state.problems[1].tags = ['AI draft'];
  state.problems[1].origin = 'ai';
  state.problems[1].accepted = true;
  state.contests[0].problems = [{ problem_id: 1, label: 'A', title: 'A plus B' }];
  await page.goto('/admin/contests/7');
  await expect(page.getByText('AI draft, accepted without review')).toBeVisible();
});

test('lets organisers pick an accepted AI draft in the contest editor dropdown', async ({ page }) => {
  const state = await mockApi(page);
  state.problems[1].tags = ['AI draft'];
  state.problems[1].origin = 'ai';
  state.problems[1].accepted = true;
  state.problems[2].tags = ['AI draft'];
  state.problems[2].origin = 'ai';
  state.problems[2].validated = true;
  state.problems[2].accepted = false;
  state.contests[0].problems = [];
  await page.goto('/admin/contests/7');
  const select = page.getByLabel('Add a validated problem');
  await expect(select.locator('option[value="1"]')).toBeEnabled();
  await expect(select.locator('option[value="2"]')).toBeDisabled();
});

test('organisers see acceptance details without the withdrawal action', async ({ page }) => {
  await mockApi(page);
  await page.route('**/api/admin/problems/1', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return json(route, 200, {
      ...problemFixtures()[1],
      tags: ['AI draft'],
      origin: 'ai',
      accepted: true,
      acceptance: { by_email: 'reviewer@example.com', at: T0, reason: 'Reviewed generated tests', live: true },
    });
  });
  await page.goto('/admin/problems/1');

  await expect(page.getByText('reviewer@example.com')).toBeVisible();
  await expect(page.getByText('Reviewed generated tests')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Withdraw acceptance' })).toHaveCount(0);
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

test('bulk accept result handles two problems with the same title', async ({ page }) => {
  await mockApi(page);
  await page.route('**/api/me', (route) => json(route, 200, { id: 1, email: 'admin@example.com', name: 'Admin', avatar_url: '', role: 'admin', theme: '', verdicts: 'standard' }));
  const problems = [1, 2].map((id) => summaryOf({
    ...problemFixtures()[id],
    title: 'Shared title',
    tags: ['AI draft'],
    origin: 'ai',
    validated: true,
    validated_at: T0,
    accepted: false,
  }));
  await page.route('**/api/admin/problems', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return json(route, 200, { problems });
  });
  await page.route('**/api/admin/problems/accept', (route) => json(route, 200, { accepted: [1, 2], refused: [] }));
  await page.goto('/admin/problems');

  const boxes = page.getByRole('checkbox', { name: 'Select Shared title' });
  await boxes.nth(0).check();
  await boxes.nth(1).check();
  await page.getByRole('button', { name: 'Accept without review' }).click();

  const dialog = page.getByRole('dialog', { name: 'Accept AI drafts without review' });
  await dialog.getByLabel('Reason').fill('Reviewed both drafts together');
  await dialog.getByRole('button', { name: 'Accept without review' }).click();
  await expect(dialog.locator('.accept-result li')).toHaveCount(2);
});
