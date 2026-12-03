// Personal data export on the Dashboard's People tab (stage H3):
// - Owner downloads both JSON and zip formats, with all 8 sections ticked by default.
// - Admin sees no Export data button by default (export_roles = owner).
// - Admin sees Export data when the owner enables export_roles = owner_admin.
import { expect, test } from '@playwright/test';
import * as screens from './mocks/screens';

test('owner exports personal data as JSON and as zip', async ({ page }) => {
  const state = await screens.mockApi(page, 'owner');
  await page.goto('/admin/dashboard');
  await expect(page.getByRole('heading', { name: 'The list' })).toBeVisible();

  // Open export dialog for Asha Rao and download JSON.
  await page.getByRole('button', { name: 'Export data for Asha Rao' }).click();
  const dialog = page.getByRole('dialog', { name: 'Export data for Asha Rao' });
  await expect(dialog).toBeVisible();

  const checkboxes = dialog.locator('input[type="checkbox"]');
  await expect(checkboxes).toHaveCount(8);
  for (let i = 0; i < 8; i++) {
    await expect(checkboxes.nth(i)).toBeChecked();
  }

  await dialog.getByLabel('Reason').fill('Verified identity in person for data copy');
  const jsonDownloadPromise = page.waitForEvent('download');
  await dialog.getByRole('button', { name: 'Export data', exact: true }).click();
  const jsonDownload = await jsonDownloadPromise;
  expect(jsonDownload.suggestedFilename()).toBe('podium-data-7-2026-12-03.json');
  await expect(dialog).not.toBeVisible();

  // Open again and download zip.
  await page.getByRole('button', { name: 'Export data for Asha Rao' }).click();
  await expect(dialog).toBeVisible();
  await dialog.getByLabel('Zip of CSV and code files').check();
  await dialog.getByLabel('Reason').fill('Student requested archive with code files');
  const zipDownloadPromise = page.waitForEvent('download');
  await dialog.getByRole('button', { name: 'Export data', exact: true }).click();
  const zipDownload = await zipDownloadPromise;
  expect(zipDownload.suggestedFilename()).toBe('podium-data-7-2026-12-03.zip');
  await expect(dialog).not.toBeVisible();

  expect(state.exports).toHaveLength(2);
  expect(state.exports[0]).toMatchObject({ id: 7, format: 'json' });
  expect(state.exports[0].sections).toHaveLength(8);
  expect(state.exports[1]).toMatchObject({ id: 7, format: 'zip' });
});

test('admin sees no export button by default and sees it when owner enables admins', async ({ page }) => {
  const state = await screens.mockApi(page, 'admin');
  await page.goto('/admin/dashboard');
  await expect(page.getByRole('heading', { name: 'The list' })).toBeVisible();
  await expect(page.getByRole('button', { name: /Export data/ })).toHaveCount(0);

  // When export_roles is owner_admin, admin sees the button and can export.
  state.organisation.export_roles = 'owner_admin';
  await page.reload();
  await expect(page.getByRole('heading', { name: 'The list' })).toBeVisible();
  await page.getByRole('button', { name: 'Export data for Asha Rao' }).click();
  const dialog = page.getByRole('dialog', { name: 'Export data for Asha Rao' });
  await expect(dialog).toBeVisible();
  await dialog.getByLabel('Reason').fill('Admin handling verified privacy request');
  const downloadPromise = page.waitForEvent('download');
  await dialog.getByRole('button', { name: 'Export data', exact: true }).click();
  const download = await downloadPromise;
  expect(download.suggestedFilename()).toBe('podium-data-7-2026-12-03.json');
});
