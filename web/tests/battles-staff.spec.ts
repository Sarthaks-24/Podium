// Battles for staff (v2.2.5, stage E2). An organiser, an admin and an owner
// see the Battles link, open /battles, see their battle name and create a
// room; battles switched off still show the off page.
import { expect, test } from '@playwright/test';
import { BattlesServer, install } from './mocks/battles';

for (const role of ['organiser', 'admin', 'owner'] as const) {
  test(`${role} opens battles, sees a name and creates a room`, async ({ page }) => {
    const server = new BattlesServer({ roles: { 2: role } });
    await install(page, server, 2);
    await page.goto('/battles');
    await expect(page.getByRole('navigation').getByRole('link', { name: 'Battles' })).toBeVisible();
    await expect(page.getByRole('textbox', { name: 'Battle name' })).toHaveValue('Player 2');
    await page.getByRole('link', { name: 'Create room' }).click();
    await page.getByLabel('Arrays').check();
    await page.getByRole('button', { name: 'Create room' }).click();
    await expect(page.getByRole('button', { name: 'Start battle' })).toBeVisible();
  });
}

test('staff see the off page when battles are off', async ({ page }) => {
  await install(page, new BattlesServer({ on: false, roles: { 2: 'admin' } }), 2);
  await page.goto('/battles');
  await expect(page.getByText('Battles are off right now')).toBeVisible();
  await expect(page.getByRole('navigation').getByRole('link', { name: 'Battles' })).toHaveCount(0);
});
