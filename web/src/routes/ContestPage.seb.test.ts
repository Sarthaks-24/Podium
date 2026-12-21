// @vitest-environment jsdom
// Student SEB screens in ContestPage (v3.0.0 stage H3, V300-94, F2, F3, F4):
// one component test per state in both the normal browser and inside SEB.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import ContestPage from './ContestPage.svelte';
import { session, type User } from '../lib/session.svelte';

let app: Record<string, unknown> | null = null;

const BASE_USER: User = {
  id: 7,
  email: 'asha@college.edu',
  name: 'Asha Rao',
  avatar_url: '',
  role: 'student',
  theme: '',
  verdicts: 'standard',
  editor_colours: 'night',
  theme_custom: null,
  leaderboards_hidden: false,
  keep_mode: 'nobody',
  remembered: false,
};

function makeContest(overrides: Record<string, unknown> = {}) {
  const now = Date.now();
  return {
    id: 4,
    slug: 'week-6',
    title: 'Week 6 exam',
    starts_at: now - 30 * 60_000,
    ends_at: now + 90 * 60_000,
    problem_count: 1,
    state: 'live',
    my_score: null,
    my_window: { started_at: now - 30 * 60_000, ends_at: now + 90 * 60_000 },
    description_md: '',
    rules: {
      min_gap_s: 30,
      max_per_problem: 15,
      unlimited_submissions: false,
      languages: ['cpp17'],
      freeze_minutes: 0,
      exam_mode: true,
      full_screen: true,
      count_focus: true,
      block_paste: true,
      block_copy: true,
      exam_exit_limit: 2,
      exam_on_limit: 'end',
    },
    honour_text: 'Work alone during this exam.',
    problems: [{ label: 'A', title: 'A plus B', my_score: null, max_score: 100, my_submission_count: 0 }],
    announcements: [],
    my_clarifications: [],
    public_clarifications: [],
    editorial_md: null,
    server_now: now,
    accepted: false,
    organiser: false,
    organised_by: ['Priya Sharma'],
    contact_email: 'priya@college.edu',
    graded: true,
    seb_required: true,
    seb_waived: false,
    ...overrides,
  };
}

function reply(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

class FakeEventSource {
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  addEventListener() {}
  close() {}
}

async function settle() {
  for (let round = 0; round < 30; round++) {
    for (let i = 0; i < 4; i++) await tick();
    await new Promise((r) => setTimeout(r, 15));
    flushSync();
    const text = document.body.textContent ?? '';
    if (!text.includes('Checking Safe Exam Browser status') && !text.includes('Loading Safe Exam Browser exit')) break;
  }
}

function mountPage(props: { slug: string; label?: string } = { slug: 'week-6' }) {
  const target = document.createElement('div');
  document.body.append(target);
  app = mount(ContestPage, { target, props });
  return target;
}

afterEach(() => {
  if (app) unmount(app);
  app = null;
  session.user = undefined;
  session.status = 'signed-out';
  document.body.innerHTML = '';
  localStorage.clear();
  sessionStorage.clear();
  vi.unstubAllGlobals();
});

describe('ContestPage SEB student states (H3)', () => {
  it('browser not started: shows Open in Safe Exam Browser, no honour code and no Start button', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) return reply(200, makeContest({ accepted: false, problems: null }));
        if (url.endsWith('/api/contests/week-6/seb/run')) {
          return reply(200, {
            run: { made_at: Date.now() - 5000, file_token: 'tok-start', file_token_expires_at: Date.now() + 600_000 },
            reconnects_used: 0,
            reconnect_limit: 2,
            signed_in: false,
          });
        }
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();

    expect(target.querySelector('a[href^="sebs://"]')?.textContent).toBe('Open in Safe Exam Browser');
    expect(target.textContent).not.toContain('Honour code');
    expect(target.textContent).not.toContain('Start the exam');
    expect(target.textContent).not.toContain('I agree, start the contest');
  });

  it('browser running (rejoin): shows Rejoin in Safe Exam Browser with reconnects left and never fetches workspace', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    const urls: string[] = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(url);
        if (url.endsWith('/api/contests/week-6')) return reply(200, makeContest({ accepted: true }));
        if (url.endsWith('/api/contests/week-6/seb/run')) {
          return reply(200, {
            run: { made_at: Date.now() - 5000, file_token: 'tok-rejoin', file_token_expires_at: Date.now() + 600_000 },
            reconnects_used: 1,
            reconnect_limit: 2,
            signed_in: true,
          });
        }
        return reply(403, { error: { code: 'seb_required', message: 'This contest runs in Safe Exam Browser.' } });
      }),
    );

    const target = mountPage({ slug: 'week-6', label: 'A' });
    await settle();

    expect(target.textContent).toContain('Rejoin in Safe Exam Browser');
    expect(target.textContent).toContain('1 of 2 reconnects left.');
    expect(target.querySelector('a[href^="sebs://"]')).not.toBeNull();
    expect(urls.filter((u) => u.includes('/problems/'))).toHaveLength(0);
  });

  it('browser running at 0 reconnects left: tells student to ask room staff', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) return reply(200, makeContest({ accepted: true }));
        if (url.endsWith('/api/contests/week-6/seb/run')) {
          return reply(200, { run: null, reconnects_used: 2, reconnect_limit: 2, signed_in: true });
        }
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();

    expect(target.textContent).toContain('Rejoin in Safe Exam Browser');
    expect(target.textContent).toContain('0 of 2 reconnects left. Ask room staff.');
    expect(target.querySelector('a[href^="sebs://"]')).toBeNull();
    expect(target.querySelector('#seb-run-password')).toBeNull();
  });

  it('browser ended early: shows Done without workspace or run password form', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    const urls: string[] = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(url);
        if (url.endsWith('/api/contests/week-6')) {
          return reply(200, makeContest({ accepted: true, my_exam: { exits: 3, allowed: 2, ended: true, exempt: false } }));
        }
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();

    expect(target.textContent).toContain('Done');
    expect(target.textContent).toContain('Your submissions are saved.');
    expect(target.querySelector('#seb-run-password')).toBeNull();
    expect(urls.filter((u) => u.includes('/problems/'))).toHaveLength(0);
  });

  it('browser contest over: shows Done notice in the browser and no Leave Safe Exam Browser button', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    const now = Date.now();
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) {
          return reply(
            200,
            makeContest({
              accepted: true,
              state: 'ended',
              starts_at: now - 3 * 3_600_000,
              ends_at: now - 3_600_000,
              my_window: { started_at: now - 3 * 3_600_000, ends_at: now - 3_600_000 },
            }),
          );
        }
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();

    expect(target.textContent).toContain('Done.');
    expect(target.textContent).not.toContain('Leave Safe Exam Browser');
    expect(target.querySelector('#seb-run-password')).toBeNull();
  });

  it('inside SEB not started: shows honour code and Start button without full-screen rules or requestFullscreen', async () => {
    session.user = { ...BASE_USER, seb_contest_id: 4 };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        matches: false,
        media: '',
        addEventListener() {},
        removeEventListener() {},
      })),
    );
    Object.defineProperty(document, 'fullscreenEnabled', { configurable: true, value: false });
    const reqFS = vi.fn(() => Promise.resolve());
    document.documentElement.requestFullscreen = reqFS;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) return reply(200, makeContest({ accepted: false, problems: null, panel_mode: 'cover' }));
        if (url.endsWith('/api/contests/week-6/start')) {
          return reply(200, makeContest({ accepted: true, my_exam: { exits: 0, allowed: 2, ended: false, exempt: false } }));
        }
        if (url.endsWith('/api/contests/week-6/exam/window')) return reply(200, { current: true });
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();

    expect(target.textContent).toContain('Honour code');
    expect(target.textContent).toContain('Work alone during this exam.');
    expect(target.textContent).toContain('Pasting is blocked.');
    expect(target.textContent).not.toContain('Full screen is required.');
    expect(target.textContent).not.toContain('This browser cannot enter full screen.');
    const startBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Start the exam');
    expect(startBtn).toBeDefined();
    expect(target.querySelector('#seb-run-password')).toBeNull();
    expect(target.querySelector('a[href="/"]')).toBeNull();

    startBtn!.click();
    await settle();
    expect(reqFS).not.toHaveBeenCalled();
  });

  it('inside SEB contest over: shows Leave Safe Exam Browser only, no workspace and no standings fetch', async () => {
    session.user = { ...BASE_USER, seb_contest_id: 4 };
    session.status = 'signed-in';
    const now = Date.now();
    const urls: string[] = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(url);
        if (url.endsWith('/api/contests/week-6')) {
          return reply(
            200,
            makeContest({
              accepted: true,
              state: 'ended',
              starts_at: now - 3 * 3_600_000,
              ends_at: now - 3_600_000,
              my_window: { started_at: now - 3 * 3_600_000, ends_at: now - 3_600_000 },
            }),
          );
        }
        if (url.endsWith('/api/contests/week-6/seb/exit')) {
          return reply(200, { plain: true, secrets_gone: false });
        }
        return reply(403, {});
      }),
    );

    // Even when a problem label is in the URL, inside SEB after end shows only plain exit.
    const target = mountPage({ slug: 'week-6', label: 'A' });
    await settle();

    const leaveBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Leave Safe Exam Browser');
    expect(leaveBtn).toBeDefined();
    expect(target.querySelector('a[href="/"]')).toBeNull();
    expect(urls.filter((u) => u.includes('/standings') || u.includes('/problems/'))).toHaveLength(0);
  });

  it('inside SEB ended early: shows Leave Safe Exam Browser and no workspace', async () => {
    session.user = { ...BASE_USER, seb_contest_id: 4 };
    session.status = 'signed-in';
    const urls: string[] = [];
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(url);
        if (url.endsWith('/api/contests/week-6')) {
          return reply(200, makeContest({ accepted: true, my_exam: { exits: 3, allowed: 2, ended: true, exempt: false } }));
        }
        if (url.endsWith('/api/contests/week-6/seb/exit')) {
          return reply(200, { plain: true, secrets_gone: false });
        }
        return reply(403, {});
      }),
    );

    const target = mountPage({ slug: 'week-6', label: 'A' });
    await settle();

    const leaveBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Leave Safe Exam Browser');
    expect(leaveBtn).toBeDefined();
    expect(urls.filter((u) => u.includes('/problems/'))).toHaveLength(0);
  });

  it('browser mode waiver: shows honour code and Start button without SEBRunPanel', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) return reply(200, makeContest({ accepted: false, seb_waived: true, problems: null }));
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();

    expect(target.textContent).toContain('Honour code');
    const startBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Start the exam');
    expect(startBtn).toBeDefined();
    expect(target.querySelector('#seb-run-password')).toBeNull();
  });

  it('inside SEB running: opens workspace without Leave, SEBRunPanel or SEBExitPanel', async () => {
    session.user = { ...BASE_USER, seb_contest_id: 4 };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        matches: false,
        media: '',
        addEventListener() {},
        removeEventListener() {},
      })),
    );
    const urls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        urls.push(url);
        if (url.endsWith('/api/contests/week-6')) {
          return reply(
            200,
            makeContest({
              accepted: true,
              rules: {
                min_gap_s: 30,
                max_per_problem: 15,
                unlimited_submissions: false,
                languages: ['cpp17'],
                freeze_minutes: 0,
                exam_mode: false,
              },
            }),
          );
        }
        if (url.includes('/api/contests/week-6/problems/A')) {
          return reply(200, {
            problem_id: 11,
            contest: 'week-6',
            label: 'A',
            revision_id: 21,
            title: 'A plus B',
            statement_md: 'Add two numbers.',
            time_limit_ms: 1000,
            memory_limit_mb: 256,
            languages: [{ id: 'cpp17', name: 'C++17' }],
            samples: [],
            starters: {},
            mode: 'whole',
            locked_top: {},
            locked_bottom: {},
            locked_code: 'shown',
            draft: null,
            submissions: [],
            can_submit: true,
            practice: false,
            refusal: null,
            window: { started_at: Date.now() - 60_000, ends_at: Date.now() + 3_600_000 },
            server_now: Date.now(),
          });
        }
        return reply(404, {});
      }),
    );

    const target = mountPage({ slug: 'week-6', label: 'A' });
    await settle();

    expect(urls.some((u) => u.includes('/api/contests/week-6/problems/A'))).toBe(true);
    expect(target.querySelector('#seb-run-password')).toBeNull();
    expect(target.textContent).not.toContain('Leave Safe Exam Browser');
    const leaveBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Leave');
    expect(leaveBtn).toBeUndefined();
  });

  it('inside SEB running with exam_mode on and non-exempt my_exam: shows workspace and statement with no full-screen cover', async () => {
    session.user = { ...BASE_USER, seb_contest_id: 4 };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'matchMedia',
      vi.fn(() => ({
        matches: false,
        media: '',
        addEventListener() {},
        removeEventListener() {},
      })),
    );
    Object.defineProperty(document, 'fullscreenElement', { configurable: true, get: () => null });
    const exits: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init?: RequestInit) => {
        if (url.endsWith('/api/contests/week-6')) {
          return reply(
            200,
            makeContest({
              accepted: true,
              panel_mode: 'cover',
              my_exam: { exits: 0, allowed: 2, ended: false, exempt: false },
            }),
          );
        }
        if (url.endsWith('/api/contests/week-6/exam/window')) return reply(200, { current: true });
        if (url.endsWith('/api/contests/week-6/exam/exit')) {
          exits.push(init?.body);
          return reply(200, { exits: exits.length, allowed: 2, ended: false });
        }
        if (url.includes('/api/contests/week-6/problems/A')) {
          return reply(200, {
            problem_id: 11,
            contest: 'week-6',
            label: 'A',
            revision_id: 21,
            title: 'A plus B',
            statement_md: 'Add two numbers.',
            time_limit_ms: 1000,
            memory_limit_mb: 256,
            languages: [{ id: 'cpp17', name: 'C++17' }],
            samples: [],
            starters: {},
            mode: 'whole',
            locked_top: {},
            locked_bottom: {},
            locked_code: 'shown',
            draft: null,
            submissions: [],
            can_submit: true,
            practice: false,
            refusal: null,
            window: { started_at: Date.now() - 60_000, ends_at: Date.now() + 3_600_000 },
            server_now: Date.now(),
          });
        }
        return reply(404, {});
      }),
    );

    const target = mountPage({ slug: 'week-6', label: 'A' });
    await settle();

    expect(target.textContent).not.toContain('You left full screen');
    expect(target.textContent).not.toContain('Exits left:');
    expect(target.textContent).not.toContain('The statement is hidden until you return to the exam.');
    expect(target.querySelector('dialog.cover')).toBeNull();
    expect(exits).toHaveLength(0);
  });

  it('refetches contest on visibilitychange when needsSEBRun is true and cleans up listener on unmount', async () => {
    session.user = { ...BASE_USER };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();

    let contestGets = 0;
    let accepted = false;
    let ended = false;
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) {
          contestGets++;
          return reply(
            200,
            makeContest({
              accepted,
              problems: accepted ? [{ label: 'A', title: 'A plus B', my_score: null, max_score: 100, my_submission_count: 0 }] : null,
              ...(accepted ? { my_exam: { exits: 0, allowed: 2, ended, exempt: false } } : {}),
            }),
          );
        }
        if (url.endsWith('/api/contests/week-6/seb/run')) {
          return reply(200, {
            run: null,
            reconnects_used: 0,
            reconnect_limit: 2,
            signed_in: accepted,
          });
        }
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();
    expect(target.textContent).toContain('Open in Safe Exam Browser');
    const getsAfterMount = contestGets;

    // Student started inside SEB, then returned to the browser tab.
    accepted = true;
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(contestGets).toBeGreaterThan(getsAfterMount);
    expect(target.textContent).toContain('Rejoin in Safe Exam Browser');

    // Exam ended early inside SEB, then student returned to the browser tab.
    const getsBeforeEnd = contestGets;
    ended = true;
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(contestGets).toBeGreaterThan(getsBeforeEnd);
    expect(target.textContent).toContain('Your exam has ended. Your submissions are saved.');

    // Unmount removes the visibilitychange listener.
    const getsBeforeUnmount = contestGets;
    unmount(app!);
    app = null;
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(contestGets).toBe(getsBeforeUnmount);
  });

  it('inside SEB when banned or load fails: hides Your contests link and guides student to room staff (DR-20)', async () => {
    session.user = { ...BASE_USER, seb_contest_id: 4 };
    session.status = 'signed-in';
    vi.stubGlobal('EventSource', FakeEventSource);
    HTMLElement.prototype.scrollIntoView = vi.fn();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url.endsWith('/api/contests/week-6')) {
          return reply(200, makeContest({ ban: { id: 1, reason: 'Rule breach', created_at: Date.now() } }));
        }
        return reply(404, {});
      }),
    );

    const target = mountPage();
    await settle();
    expect(target.querySelector('a[href="/"]')).toBeNull();
    expect(target.textContent).toContain('Ask room staff to close Safe Exam Browser.');

    unmount(app!);
    app = null;
    document.body.innerHTML = '';

    vi.stubGlobal('fetch', vi.fn(async () => reply(404, { error: { code: 'not_found', message: 'Not found.' } })));
    const missingTarget = mountPage();
    await settle();
    expect(missingTarget.querySelector('a[href="/"]')).toBeNull();
  });
});
