// Tab titles and headings of the v3.0.0 Safe Exam Browser screens: the
// organiser sheet and the SEB sign-in page. titles.spec.ts lists both paths.
import { expect, test } from '@playwright/test';
import * as contests from './mocks/contests';

test('organiser sheet has one h1 and its own tab title', async ({ page }) => {
  await contests.mockApi(page, { who: 'admin', phase: 'during', seb: true });
  await page.goto('/admin/contests/4/seb-sheet');
  await expect(page.getByText('k7Pq-2mXd-9vRa')).toBeVisible();
  await expect(page.locator('h1')).toHaveCount(1);
  await expect(page).toHaveTitle(/^Organiser sheet · .+ · podium$/);
});

test('SEB sign-in page has one h1 and its own tab title', async ({ page }) => {
  await contests.mockApi(page, { who: 'student', phase: 'during', seb: true });
  await page.goto('/seb/week-6/login');
  await expect(page.locator('h1')).toHaveCount(1);
  await expect(page).toHaveTitle('Sign in to the exam · podium');
});
