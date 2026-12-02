// Bulk tag removal from the organiser's problem bank.
import { expect, test } from '@playwright/test';
import { json, mockApi, problemFixtures, summaryOf } from './mocks/problems';

test('removes a selected tag from many problems without offering the AI draft tag', async ({ page }) => {
  await mockApi(page);
  const problems = Object.values(problemFixtures()).filter((p) => !p.archived).map((p) => summaryOf({
    ...p,
    tags: p.id === 1 ? ['math', 'AI Draft'] : p.id === 2 ? ['math', 'algebra'] : p.tags,
    validated: true,
  }));
  await page.route('**/api/admin/problems', (route) => route.request().method() === 'GET'
    ? json(route, 200, { problems })
    : route.fallback());
  const removals: { ids: number[]; tag: string }[] = [];
  await page.route('**/api/admin/problems/tags/remove', async (route) => {
    const body = route.request().postDataJSON() as { ids: number[]; tag: string };
    removals.push(body);
    return json(route, 200, { changed: body.ids });
  });

  await page.goto('/admin/problems');
  await page.getByRole('checkbox', { name: 'Select A plus B' }).check();
  await page.getByRole('checkbox', { name: 'Select Interval covering' }).check();

  const picker = page.getByLabel('Tag to remove');
  await expect(picker).toBeVisible();
  await expect(picker.getByRole('option', { name: 'AI Draft', exact: true })).toHaveCount(0);
  await picker.selectOption({ label: 'math' });
  await page.getByRole('button', { name: 'Remove tag', exact: true }).click();

  await expect.poll(() => removals).toEqual([{ ids: [2, 1], tag: 'math' }]);
  await expect(page.getByRole('status').filter({ hasText: 'Removed tag' })).toContainText('2 problems');
  await expect(page.getByRole('row', { name: /A plus B/ }).locator('td.tags')).toHaveText('');
  await expect(page.getByRole('row', { name: /Interval covering/ }).locator('td.tags')).toHaveText('algebra');
});
