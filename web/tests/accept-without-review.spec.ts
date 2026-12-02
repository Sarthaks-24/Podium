import { expect, test } from '@playwright/test';
import { json, mockApi, problemFixtures, summaryOf, T0 } from './mocks/problems';

test('accepts eligible AI drafts with a reason, shows refusals and updates the badge', async ({ page }) => {
  await mockApi(page);
  await page.route('**/api/me', (route) => json(route, 200, { id: 1, email: 'admin@example.com', name: 'Admin', avatar_url: '', role: 'admin', theme: '', verdicts: 'standard' }));

  const problems = [1, 2].map((id) => summaryOf({
    ...problemFixtures()[id],
    tags: ['AI draft'],
    origin: 'ai',
    validated: true,
    validated_at: T0,
    accepted: false,
  }));
  let acceptedIds: number[] = [];
  await page.route('**/api/admin/problems', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    return json(route, 200, { problems: problems.map((p) => ({ ...p, accepted: acceptedIds.includes(Number(p.id)) })) });
  });
  await page.route('**/api/admin/problems/accept', (route) => {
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
  await expect(dialog.getByText('Use a reason between 10 and 500 characters.')).toBeVisible();

  await dialog.getByLabel('Reason').fill('Reviewed generated tests');
  await dialog.getByRole('button', { name: 'Accept without review' }).click();
  await expect(dialog.getByText('Accepted', { exact: true })).toBeVisible();
  await expect(dialog.getByText('A plus B', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Refused', { exact: true })).toBeVisible();
  await expect(dialog.getByText('Interval covering: Problem is being checked.', { exact: true })).toBeVisible();
  await expect(page.getByText('AI draft, accepted without review')).toBeVisible();
});
