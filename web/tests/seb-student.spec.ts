// Student Safe Exam Browser flow (v3.0.0 stage H3, V300-94, F2, F3, F4):
// covers start in the normal browser (no browser Start, used-link message),
// sign-in and start inside SEB (honour text and Start only inside SEB, no
// Leave button), submit, leave/rejoin in the normal browser with reconnects
// left and 0-left Ask room staff, and plain exit inside SEB after end.
import { expect, test, type Page } from '@playwright/test';
import * as contests from './mocks/contests';

interface SEBFlowState {
  inSEB: boolean;
  phase: contests.Phase;
  accepted: boolean;
  endedEarly: boolean;
  run: {
    made_at: number;
    file_token: string;
    file_token_expires_at: number;
    file_used?: boolean;
    file_expired?: boolean;
  } | null;
  reconnectsUsed: number;
  reconnectLimit: number;
  signedIn: boolean;
  workspaceCalls: string[];
  exitPosts: number;
  submits: number;
  quitHit: string | null;
}

async function setupSEBFlow(page: Page, initial: Partial<SEBFlowState> = {}) {
  const api = await contests.mockApi(page, {
    who: 'student',
    phase: initial.phase ?? 'ready',
    seb: true,
    exam: { exam_mode: true, exam_exit_limit: 2, exam_on_limit: 'end' },
  });

  const flow: SEBFlowState = {
    inSEB: initial.inSEB ?? false,
    phase: initial.phase ?? 'ready',
    accepted: initial.accepted ?? false,
    endedEarly: initial.endedEarly ?? false,
    run: initial.run ?? null,
    reconnectsUsed: initial.reconnectsUsed ?? 0,
    reconnectLimit: initial.reconnectLimit ?? 2,
    signedIn: initial.signedIn ?? false,
    workspaceCalls: [],
    exitPosts: 0,
    submits: 0,
    quitHit: null,
  };

  // SEB is a kiosk where document.fullscreenElement is never set (DR-1).
  // Spy on requestFullscreen so tests confirm SEB never asks for browser full screen.
  await page.addInitScript(() => {
    const w = window as unknown as { fullscreenRequests: number };
    w.fullscreenRequests = 0;
    Object.defineProperty(Document.prototype, 'fullscreenElement', { configurable: true, get: () => null });
    Element.prototype.requestFullscreen = () => {
      w.fullscreenRequests++;
      return Promise.reject(new Error('not supported in kiosk'));
    };
  });

  // Intercept the quit URL navigation so Chromium stays on the test page and we can assert it.
  await page.route('**/seb/quit/**', (route) => {
    flow.quitHit = route.request().url();
    return route.fulfill({ status: 200, contentType: 'text/html', body: '<h1>Quit reached</h1>' });
  });

  // Override SEB-specific endpoints on top of contests.mockApi (Playwright matches newest route first).
  await page.route('**/api/me', (route) =>
    contests.json(route, 200, flow.inSEB ? { ...contests.STUDENT, seb_contest_id: 4 } : contests.STUDENT),
  );

  await page.route('**/api/contests/week-6', (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const now = Date.now();
    const ended = flow.phase === 'after';
    const startsAt = ended ? now - 4 * 3_600_000 : now - 30 * 60_000;
    const endsAt = ended ? now - 60_000 : now + 90 * 60_000;
    return contests.json(route, 200, {
      id: 4,
      slug: 'week-6',
      title: 'Week 6 contest',
      starts_at: startsAt,
      ends_at: endsAt,
      problem_count: 3,
      state: ended ? 'ended' : 'live',
      my_score: ended ? 100 : null,
      max_score: 300,
      my_window: { started_at: startsAt, ends_at: endsAt },
      description_md: '',
      rules: {
        min_gap_s: 30,
        max_per_problem: 15,
        unlimited_submissions: false,
        languages: ['cpp17', 'python3'],
        freeze_minutes: 0,
        practice_after_end: false,
        exam_mode: true,
        full_screen: true,
        count_focus: true,
        block_paste: true,
        block_copy: true,
        exam_exit_limit: 2,
        exam_on_limit: 'end',
      },
      honour_text: 'Work alone during this exam.',
      problems: flow.accepted || ended
        ? contests.PROBLEMS.map((p) => ({
            label: p.label,
            title: p.title,
            my_score: ended && p.label === 'A' ? 100 : null,
            max_score: p.max,
            my_submission_count: flow.submits,
            revision_id: 10 + p.id,
          }))
        : null,
      accepted: flow.accepted,
      organiser: false,
      organised_by: ['Priya Sharma'],
      contact_email: 'priya@college.edu',
      graded: true,
      announcements: [],
      my_clarifications: [],
      public_clarifications: [],
      editorial_md: null,
      seb_required: true,
      seb_waived: false,
      ...(flow.accepted ? { my_exam: { exits: 0, allowed: 2, ended: flow.endedEarly, exempt: false } } : {}),
      panel_mode: 'off',
      server_now: now,
    });
  });

  await page.route('**/api/contests/week-6/start', (route) => {
    if (!flow.inSEB) {
      return contests.apiError(route, 403, 'seb_required', 'This contest runs in Safe Exam Browser.');
    }
    flow.accepted = true;
    api.accepted = true;
    return route.fallback();
  });

  await page.route('**/api/contests/week-6/problems/**', (route) => {
    flow.workspaceCalls.push(route.request().url());
    if (!flow.inSEB && flow.phase !== 'after') {
      return contests.apiError(route, 403, 'seb_required', 'This contest runs in Safe Exam Browser.');
    }
    if (route.request().method() === 'POST' && route.request().url().endsWith('/submit')) {
      flow.submits++;
    }
    return route.fallback();
  });

  await page.route('**/api/contests/week-6/seb/run', (route) =>
    contests.json(route, 200, {
      run: flow.run,
      reconnects_used: flow.reconnectsUsed,
      reconnect_limit: flow.reconnectLimit,
      signed_in: flow.signedIn,
    }),
  );

  await page.route('**/api/contests/week-6/seb/run-password', (route) => {
    const now = Date.now();
    flow.run = {
      made_at: now,
      file_token: `tok-${now}`,
      file_token_expires_at: now + 600_000,
    };
    return contests.json(route, 201, flow.run);
  });

  await page.route('**/api/seb/week-6/login', (route) => {
    flow.inSEB = true;
    flow.signedIn = true;
    flow.run = null;
    return contests.json(route, 200, { contest: 'week-6' });
  });

  await page.route('**/api/contests/week-6/seb/exit', (route) => {
    if (!flow.inSEB) {
      return contests.apiError(route, 403, 'seb_required', 'This contest runs in Safe Exam Browser.');
    }
    const plain = flow.phase === 'after' || flow.endedEarly;
    if (route.request().method() === 'GET') {
      return contests.json(route, 200, { plain, secrets_gone: false });
    }
    flow.exitPosts++;
    if (!plain) {
      return contests.apiError(route, 403, 'exam_not_over', 'You cannot leave Safe Exam Browser while the exam is running.');
    }
    return contests.json(route, 200, { quit_url: '/seb/quit/secret-quit-test', plain: true });
  });

  return { flow, api };
}

test('student SEB flow: browser start, SEB sign-in and submit, browser rejoin, and plain exit', async ({ page }) => {
  const { flow, api } = await setupSEBFlow(page, { inSEB: false, phase: 'ready', accepted: false });

  // 1. Not started (normal browser): no honour code, no browser Start button.
  await page.goto('/contests/week-6');
  await expect(page.getByRole('heading', { name: 'Open in Safe Exam Browser' })).toBeVisible();
  await expect(page.getByRole('button', { name: /Start the exam|I agree, start the contest/ })).toHaveCount(0);
  await expect(page.getByRole('heading', { name: 'Honour code' })).toHaveCount(0);

  // Make a run password -> sebs:// link appears.
  await page.getByLabel('Run password').fill('my-exam-pass-1');
  await page.getByRole('button', { name: 'Make run password' }).click();
  const openLink = page.getByRole('link', { name: 'Open in Safe Exam Browser' });
  await expect(openLink).toBeVisible();
  await expect(openLink).toHaveAttribute('href', /^sebs:\/\//);

  // Simulate SEB fetching the one-use file, then reloading the normal browser -> used-link message.
  flow.run = { made_at: flow.run!.made_at, file_token: '', file_token_expires_at: 0, file_used: true };
  await page.reload();
  await expect(page.getByText('Link used. If Safe Exam Browser did not open, make a new run password.')).toBeVisible();
  await expect(page.getByRole('link', { name: /Safe Exam Browser/ })).toHaveCount(0);

  // 2. Inside SEB: sign in -> honour text and Start appear only inside SEB -> start -> submit, no Leave button.
  await page.goto('/seb/week-6/login');
  await page.getByLabel('College email').fill('asha@college.edu');
  await page.getByLabel('Run password').fill('my-exam-pass-1');
  await page.getByRole('button', { name: 'Sign in' }).click();

  await expect(page.getByRole('heading', { name: 'Honour code' })).toBeVisible();
  await expect(page.getByText('Work alone during this exam.')).toBeVisible();
  await expect(page.getByText('Full screen is required.')).toHaveCount(0);
  await page.getByRole('button', { name: 'Start the exam' }).click();

  await expect(page.getByRole('button', { name: 'Submit', exact: true })).toBeVisible();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(page.getByText(/Exits left/)).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Leave', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Leave Safe Exam Browser' })).toHaveCount(0);
  expect(await page.evaluate(() => (window as unknown as { fullscreenRequests: number }).fullscreenRequests)).toBe(0);

  await page.keyboard.press('F12');
  await expect.poll(() => api.signs.length).toBe(1);
  expect(api.signs[0]).toMatchObject({ kind: 'devtools_key' });

  await expect.poll(() => api.windowRef.current).toBeTruthy();
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  await expect.poll(() => flow.submits).toBe(1);
  await expect.poll(() => api.submits.length).toBe(1);

  // Reload inside SEB (sessionStorage preserved): wait for openWindow's BroadcastChannel ping
  // and window reclaim to finish before checking the cover or clearing sessionStorage.
  const reloadClaim = page.waitForResponse((res) => res.url().endsWith('/api/contests/week-6/exam/window'));
  await page.reload();
  expect((await reloadClaim).status()).toBe(200);
  await expect(page.getByRole('button', { name: 'Submit', exact: true })).toBeVisible();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  expect(api.exitPosts).toHaveLength(0);

  // Relaunch SEB (sessionStorage cleared): claims new window via Use this window instead, then opens workspace with no full-screen cover.
  await page.evaluate(() => sessionStorage.clear());
  await page.reload();
  await expect(page.getByText('This exam is now open in another window.')).toBeVisible();
  await page.getByRole('button', { name: 'Use this window instead' }).click();
  await expect(page.getByRole('alertdialog')).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Submit', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Submit', exact: true }).click();
  await expect.poll(() => flow.submits).toBe(2);
  await expect.poll(() => api.submits.length).toBe(2);
  expect(api.exitPosts).toHaveLength(0);

  // 3. Left SEB -> back in normal browser during the running exam: sees Rejoin page, zero workspace calls.
  // Unload the SEB page first so its beforeunload draft flush completes as the SEB session.
  await page.goto('about:blank');
  flow.inSEB = false;
  flow.reconnectsUsed = 1;
  flow.workspaceCalls = [];
  await page.goto('/contests/week-6/problems/A');
  await expect(page.getByRole('heading', { name: 'Rejoin in Safe Exam Browser' })).toBeVisible();
  await expect(page.getByText('1 of 2 reconnects left.')).toBeVisible();
  expect(flow.workspaceCalls).toHaveLength(0);

  await page.getByLabel('Run password').fill('rejoin-pass-2');
  await page.getByRole('button', { name: 'Make run password' }).click();
  await expect(page.getByRole('link', { name: 'Reopen in Safe Exam Browser' })).toHaveAttribute('href', /^sebs:\/\//);

  // At 0 reconnects left: tells student to ask room staff.
  flow.reconnectsUsed = 2;
  flow.run = null;
  await page.reload();
  await expect(page.getByText('0 of 2 reconnects left. Ask room staff.')).toBeVisible();
  await expect(page.getByLabel('Run password')).toHaveCount(0);

  // 4. Contest over: Done in the browser, plain Leave Safe Exam Browser inside SEB.
  flow.phase = 'after';
  await page.goto('/contests/week-6');
  await expect(page.getByText('Done. Your submissions are saved. You can close this page.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Leave Safe Exam Browser' })).toHaveCount(0);

  flow.inSEB = true;
  await page.goto('/contests/week-6/problems/A');
  const leaveBtn = page.getByRole('button', { name: 'Leave Safe Exam Browser' });
  await expect(leaveBtn).toBeVisible();
  await leaveBtn.click();
  await expect.poll(() => flow.exitPosts).toBe(1);
  await expect.poll(() => flow.quitHit).toContain('/seb/quit/secret-quit-test');
});

test('student SEB flow: Finish exam permanently ends attempt and unlocks plain Leave Safe Exam Browser', async ({ page }) => {
  let finished = false;
  const { flow } = await setupSEBFlow(page, { inSEB: true, phase: 'during', accepted: true });

  await page.route('**/api/contests/week-6/exam/finish', (route) => {
    finished = true;
    flow.endedEarly = true;
    return contests.json(route, 200, { ended: true, finished: true });
  });
  await page.route('**/api/contests/week-6', (route) => {
    if (route.request().method() !== 'GET' || !finished) return route.fallback();
    const now = Date.now();
    return contests.json(route, 200, {
      id: 4,
      slug: 'week-6',
      title: 'Week 6 contest',
      starts_at: now - 30 * 60_000,
      ends_at: now + 90 * 60_000,
      problem_count: 3,
      state: 'live',
      my_score: 100,
      max_score: 300,
      my_window: { started_at: now - 30 * 60_000, ends_at: now + 90 * 60_000 },
      description_md: '',
      rules: {
        min_gap_s: 30,
        max_per_problem: 15,
        unlimited_submissions: false,
        languages: ['cpp17', 'python3'],
        freeze_minutes: 0,
        practice_after_end: false,
        exam_mode: true,
        full_screen: true,
        count_focus: true,
        block_paste: true,
        block_copy: true,
        exam_exit_limit: 2,
        exam_on_limit: 'end',
      },
      honour_text: 'Work alone during this exam.',
      problems: contests.PROBLEMS.map((p) => ({
        label: p.label,
        title: p.title,
        my_score: p.label === 'A' ? 100 : null,
        max_score: p.max,
        my_submission_count: 1,
        revision_id: 10 + p.id,
      })),
      accepted: true,
      organiser: false,
      organised_by: ['Priya Sharma'],
      contact_email: 'priya@college.edu',
      graded: true,
      announcements: [],
      my_clarifications: [],
      public_clarifications: [],
      editorial_md: null,
      seb_required: true,
      seb_waived: false,
      my_exam: { exits: 0, allowed: 2, ended: true, finished: true, exempt: false },
      panel_mode: 'off',
      server_now: now,
    });
  });

  await page.goto('/contests/week-6/problems/A');
  await expect(page.getByRole('button', { name: 'Submit', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Finish exam' }).click();
  await expect(page.getByRole('heading', { name: 'Finish the exam?' })).toBeVisible();
  await page.getByRole('dialog').getByRole('button', { name: 'Finish exam' }).click();

  await expect(page.getByText('You finished the exam. Your submissions are saved.')).toBeVisible();
  const leaveBtn = page.getByRole('button', { name: 'Leave Safe Exam Browser' });
  await expect(leaveBtn).toBeVisible();
  await leaveBtn.click();
  await expect.poll(() => flow.exitPosts).toBe(1);
  await expect.poll(() => flow.quitHit).toContain('/seb/quit/secret-quit-test');
});
