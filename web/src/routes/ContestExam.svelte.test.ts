// @vitest-environment jsdom
// ContestExam route tests for v3.0.0 review fixes: request sequence guard,
// keeping the last good dashboard on transient poll failure, SEB-signed-in
// students without an exam attempt, and pre-start checklist auto-hide on tick.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import ContestExam from './ContestExam.svelte';
import { serverClock } from '../lib/clock';
import { session, type User } from '../lib/session.svelte';
import { refreshTicker } from '../lib/ticker.svelte';

let app: Record<string, unknown> | null = null;

const ORGANISER: User = {
  id: 2,
  email: 'arjun.mehta@college.edu',
  name: 'Arjun Mehta',
  avatar_url: '',
  role: 'organiser',
  theme: '',
  verdicts: 'standard',
  editor_colours: 'night',
  theme_custom: null,
  leaderboards_hidden: false,
  keep_mode: 'nobody',
  remembered: false,
};

function reply(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

class FakeEventSource {
  static latest: FakeEventSource | null = null;
  onopen: ((ev: Event) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  private listeners = new Map<string, ((ev: MessageEvent) => void)[]>();

  constructor() {
    FakeEventSource.latest = this;
  }

  addEventListener(type: string, cb: (ev: MessageEvent) => void) {
    const list = this.listeners.get(type) ?? [];
    list.push(cb);
    this.listeners.set(type, list);
  }

  emit(type: string, data: unknown) {
    const ev = { data: JSON.stringify(data) } as MessageEvent;
    for (const cb of this.listeners.get(type) ?? []) cb(ev);
  }

  close() {}
}

function makeAdminContest(now: number, over: Record<string, unknown> = {}) {
  return {
    id: 4,
    slug: 'week-6',
    title: 'Week 6 exam',
    starts_at: now - 30 * 60_000,
    ends_at: now + 90 * 60_000,
    close_at: now + 90 * 60_000,
    problem_count: 1,
    state: 'live',
    published: true,
    archived: false,
    paused: false,
    extended_minutes: 0,
    exam_mode: true,
    seb_required: true,
    flag_policy: 'review',
    panel_mode: 'flag',
    editorial_md: '',
    editorial_published: false,
    revealed_at: null,
    problems: [],
    default_honour_text: '',
    judge_last_claim_at: null,
    unanswered: 0,
    server_now: now,
    ...over,
  };
}

function makeExam(students: unknown[] = []) {
  return {
    exam_mode: true,
    limit: 3,
    on_limit: 'end',
    panel_mode: 'flag',
    flag_policy: 'review',
    max_flags: 5,
    seb_required: true,
    seb_turned_off: false,
    students,
  };
}

function makeSEB(runs: unknown[] = []) {
  return {
    seb_required: true,
    turned_off: false,
    settings_version: 1,
    waivers: [],
    runs,
    key_unverified: 0,
    flags: [],
    outside_seb: 0,
    master_confirmed_at: null,
    master_confirmed_by: '',
  };
}

async function settle() {
  for (let i = 0; i < 6; i++) {
    if (vi.isFakeTimers()) await vi.advanceTimersByTimeAsync(0);
    else await new Promise((r) => setTimeout(r, 0));
    await tick();
  }
  flushSync();
}

function mountExam(id = '4') {
  session.user = ORGANISER;
  const target = document.createElement('div');
  document.body.append(target);
  app = mount(ContestExam, { target, props: { id } });
  return target;
}

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
  session.user = undefined;
  FakeEventSource.latest = null;
  serverClock.offset = 0;
  serverClock.rtt = Number.POSITIVE_INFINITY;
  refreshTicker();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe('ContestExam route', () => {
  it('ignores stale loadAll responses and keeps the dashboard mounted on transient poll failures', async () => {
    vi.useFakeTimers();
    const now = new Date('2026-12-21T10:00:00Z').getTime();
    vi.setSystemTime(now);
    refreshTicker();
    vi.stubGlobal('EventSource', FakeEventSource);

    let examCall = 0;
    const stale: { resolve?: (r: Response) => void } = {};

    const studentRow = (id: number, name: string) => ({
      user_id: id,
      name,
      email: `${name.toLowerCase().replace(' ', '.')}@college.edu`,
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
    });

    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith('/api/admin/contests/4')) return reply(200, makeAdminContest(now));
      if (url.endsWith('/api/admin/contests/4/exam/flags')) return reply(200, { flags: [], total: 0 });
      if (url.endsWith('/api/admin/contests/4/seb')) return reply(200, makeSEB());
      if (url.endsWith('/api/admin/contests/4/exam')) {
        examCall++;
        if (examCall === 1) return reply(200, makeExam([studentRow(7, 'Asha Rao')]));
        if (examCall === 2) {
          return new Promise<Response>((resolve) => {
            stale.resolve = resolve;
          });
        }
        if (examCall === 3) return reply(200, makeExam([studentRow(8, 'Bilal Khan')]));
        if (examCall === 4) return reply(500, { error: { code: 'internal', message: 'Temporary database busy.' } });
        return reply(200, makeExam([studentRow(8, 'Bilal Khan')]));
      }
      return reply(404, { code: 'not_found', message: 'Not found.' });
    }));

    const target = mountExam();
    await settle();
    expect(target.querySelector('table[data-table="students"]')?.textContent).toContain('Asha Rao');

    // Start poll #2 (slow, stale) via SSE, then start poll #3 (fast, newer).
    FakeEventSource.latest?.emit('seb_reconnect', { contest_id: 4 });
    await settle();
    FakeEventSource.latest?.emit('seb_reconnect', { contest_id: 4 });
    await settle();
    expect(target.querySelector('table[data-table="students"]')?.textContent).toContain('Bilal Khan');

    // Now resolve the older poll #2: it must not overwrite Bilal Khan.
    stale.resolve?.(reply(200, makeExam([studentRow(99, 'Stale Student')])));
    await settle();
    expect(target.querySelector('table[data-table="students"]')?.textContent).toContain('Bilal Khan');
    expect(target.querySelector('table[data-table="students"]')?.textContent).not.toContain('Stale Student');

    // Trigger poll #4 which fails transiently: dashboard must remain mounted with an alert line.
    await vi.advanceTimersByTimeAsync(15_000);
    await settle();
    expect(target.querySelector('table[data-table="students"]')?.textContent).toContain('Bilal Khan');
    expect(target.querySelector('[role="alert"]')?.textContent).toContain('Temporary database busy.');

    // Next successful poll clears the error line.
    await vi.advanceTimersByTimeAsync(15_000);
    await settle();
    expect(target.querySelector('[role="alert"]')).toBeNull();
  });

  it('gives a SEB-signed-in student without an attempt only SEB-level actions (no attempt-only 404 menu items)', async () => {
    const now = Date.now();
    vi.stubGlobal('EventSource', FakeEventSource);
    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith('/api/admin/contests/4')) return reply(200, makeAdminContest(now));
      if (url.endsWith('/api/admin/contests/4/exam')) return reply(200, makeExam([]));
      if (url.endsWith('/api/admin/contests/4/exam/flags')) return reply(200, { flags: [], total: 0 });
      if (url.endsWith('/api/admin/contests/4/seb')) {
        return reply(200, makeSEB([
          {
            user_id: 21,
            name: 'Meera Iyer',
            email: 'meera@college.edu',
            made_at: now - 60_000,
            used_at: now - 30_000,
            ended_at: null,
            has_password: false,
            key_unverified: false,
            seb_version: '3.8',
            live: true,
            last_seen_at: now - 5_000,
            login_wait_s: 0,
            reconnects_used: 0,
            reconnect_limit: 2,
          },
        ]));
      }
      return reply(404, { code: 'not_found', message: 'Not found.' });
    }));

    const target = mountExam();
    await settle();

    const studentsTable = target.querySelector('table[data-table="students"]')!;
    expect(studentsTable.textContent).toContain('Meera Iyer');
    expect(studentsTable.textContent).toContain('Signed in');
    expect(target.textContent).toContain('0 in the exam');

    const moreBtn = studentsTable.querySelector<HTMLButtonElement>('button[aria-controls="student-more-21"]')!;
    expect(moreBtn).toBeTruthy();
    moreBtn.click();
    await settle();

    const menu = target.querySelector<HTMLUListElement>('#student-more-21')!;
    expect(menu.hidden).toBe(false);
    const menuLabels = [...menu.querySelectorAll('button')].map((b) => b.textContent?.trim() ?? '');
    expect(menuLabels).toContain('Give one more reconnect');
    expect(menuLabels).toContain('Browser mode');
    expect(menuLabels).not.toContain('Change exits allowed');
    expect(menuLabels).not.toContain('Exempt from full screen');
    expect(menuLabels).not.toContain('Reset exits');
  });

  it('hides the pre-start checklist automatically once the contest start time is reached', async () => {
    vi.useFakeTimers();
    const now = new Date('2026-12-21T10:00:00Z').getTime();
    vi.setSystemTime(now);
    refreshTicker();
    vi.stubGlobal('EventSource', FakeEventSource);

    vi.stubGlobal('fetch', vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url.endsWith('/api/admin/contests/4')) {
        return reply(200, makeAdminContest(now, { state: 'upcoming', starts_at: now + 3_000, ends_at: now + 3_600_000, close_at: now + 3_600_000 }));
      }
      if (url.endsWith('/api/admin/contests/4/exam')) return reply(200, makeExam([]));
      if (url.endsWith('/api/admin/contests/4/exam/flags')) return reply(200, { flags: [], total: 0 });
      if (url.endsWith('/api/admin/contests/4/seb')) return reply(200, makeSEB());
      return reply(404, { code: 'not_found', message: 'Not found.' });
    }));

    const target = mountExam();
    await settle();
    expect(target.querySelector('[aria-labelledby="exam-checklist-heading"]')).not.toBeNull();

    await vi.advanceTimersByTimeAsync(4_000);
    await settle();
    expect(target.querySelector('[aria-labelledby="exam-checklist-heading"]')).toBeNull();
  });
});
