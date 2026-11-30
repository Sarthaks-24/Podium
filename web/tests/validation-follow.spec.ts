// The problem editor follows its judge jobs to the end (v2.2.0 stage L4,
// found by the live suite). The server queues each step in the transaction
// that ends the one before: inputs, then outputs, then the validation. The
// editor polls, so a step can start and end between two looks; it must
// still follow the validation, or it says "Not validated" until a reload.
import { expect, test, type Page, type Route } from '@playwright/test';
import { mockApi } from './mocks/ai';

const json = (route: Route, body: unknown) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
const none = (route: Route) =>
  route.fulfill({ status: 404, contentType: 'application/json', body: JSON.stringify({ error: { code: 'not_found', message: 'There is none yet.' } }) });

/** Outputs that were made and whose end queued the validation. */
const outputsDone = { id: 2, state: 'done', results: [], summary: { applied: 4, problems: [], validating: true }, error: null };

const validationQueued = () => ({
  id: 3, state: 'queued', content_hash: 'h', current: true, queued_at: Date.now(), finished_at: null, queue_position: 1,
  compile: [], tests: [], summary: null, error: null,
});

/** Answers the three job routes of problem 20 (it has a generator) over the usual mock, which `install` puts in first. */
async function jobs(
  page: Page,
  answer: { inputs(r: Route): Promise<void>; outputs(r: Route): Promise<void>; validation(r: Route): Promise<void> },
  install = true,
) {
  if (install) await mockApi(page, { key: 'active' });
  await page.route('**/api/admin/problems/20/input-generation', (r) => answer.inputs(r));
  await page.route('**/api/admin/problems/20/generation', (r) => answer.outputs(r));
  await page.route('**/api/admin/problems/20/validation', (r) => answer.validation(r));
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/admin/problems/20');
}

test('outputs that were made before the first look still lead to the validation', async ({ page }) => {
  let inputReads = 0;
  let inputsDone = false;
  await jobs(page, {
    inputs: (r) => {
      inputsDone = ++inputReads > 1;
      return json(r, {
        id: 1, state: inputsDone ? 'done' : 'running', planned: 4, results: [],
        summary: inputsDone ? { applied: 4, problems: [], generating_outputs: true } : null, error: null,
      });
    },
    // The judge is quick: by the first look after the inputs, the outputs are made.
    outputs: (r) => (inputsDone ? json(r, outputsDone) : none(r)),
    validation: (r) => (inputsDone ? json(r, validationQueued()) : none(r)),
  });
  await expect(page.getByText(/^Validating/).first()).toBeVisible({ timeout: 10_000 });
});

test('outputs that end while the page loads still lead to the validation', async ({ page }) => {
  // The outputs end at the page's look at them, and that queues the validation.
  let outputsRead = false;
  await jobs(page, {
    inputs: (r) => json(r, { id: 1, state: 'done', planned: 4, results: [], summary: { applied: 4, problems: [], generating_outputs: true }, error: null }),
    outputs: (r) => {
      outputsRead = true;
      return json(r, outputsDone);
    },
    validation: (r) => (outputsRead ? json(r, validationQueued()) : none(r)),
  });
  await expect(page.getByText(/^Validating/).first()).toBeVisible({ timeout: 10_000 });
});

test('a validation that passed before the first look shows the problem as validated', async ({ page }) => {
  // The problem as the usual mock serves it, to answer it with validated off until the validation has been read.
  await mockApi(page, { key: 'active' });
  await page.goto('/admin/problems/20');
  const base = await page.evaluate(async () => (await (await fetch('/api/admin/problems/20')).json()) as Record<string, unknown>);

  let inputReads = 0;
  let inputsDone = false;
  let validationRead = false;
  await page.route('**/api/admin/problems/20', (r) => json(r, { ...base, validated: validationRead }));
  await jobs(
    page,
    {
      inputs: (r) => {
        inputsDone = ++inputReads > 1;
        return json(r, {
          id: 1, state: inputsDone ? 'done' : 'running', planned: 4, results: [],
          summary: inputsDone ? { applied: 4, problems: [], generating_outputs: true } : null, error: null,
        });
      },
      outputs: (r) => (inputsDone ? json(r, outputsDone) : none(r)),
      // Quick judge: the validation has passed by the first look, and only then is the problem validated.
      validation: async (r) => {
        if (!inputsDone) return none(r);
        await new Promise((done) => setTimeout(done, 300));
        validationRead = true;
        return json(r, {
          ...validationQueued(), state: 'passed', content_hash: base.content_hash, queue_position: null, finished_at: Date.now(),
          summary: { reference_passed: 4, reference_total: 4, brute_agreed: 4, brute_total: 4, validator_accepted: 4, validator_total: 4, max_time_ms: 30, problems: [] },
        });
      },
    },
    false,
  );
  await expect(page.getByRole('link', { name: /^Validated, [0-9]+ tests/ })).toBeVisible({ timeout: 10_000 });
});
