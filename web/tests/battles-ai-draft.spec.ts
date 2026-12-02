import { expect, test } from '@playwright/test';
import { json, mockApi } from './mocks/problems';

const MESSAGE = 'This problem is an AI draft that nobody has reviewed or accepted. Review it, or accept it without review, before allowing it in battles.';

test('shows the AI draft refusal when allowing it in battles', async ({ page }) => {
  const state = await mockApi(page);
  Object.assign(state.problems[1], { origin: 'ai', tags: ['ai draft'] });
  await page.route('**/api/admin/problems/1/battle', async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback();
    return json(route, 422, { error: { code: 'ai_draft', message: MESSAGE } });
  });

  await page.goto('/admin/problems/1');
  await page.getByRole('tab', { name: 'Checking' }).click();
  await page.locator('#battles summary').click();
  await page.getByRole('checkbox', { name: 'Allowed in battles' }).check();
  await page.getByRole('button', { name: 'Save battle settings' }).click();

  await expect(page.getByRole('alert')).toHaveText(MESSAGE);
});
