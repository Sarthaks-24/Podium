// @vitest-environment jsdom
// ExamCover inside Safe Exam Browser (DR-1): SEB runs as a kiosk where
// document.fullscreenElement is never set, so full-screen covers and exit
// counting must not apply, while dev tools signs, single-window claim across
// reloads and SEB relaunches, and the ended dialog with plain exit stay active.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import ExamCover from './ExamCover.svelte';
import { BLUR_GRACE_MS, closeWindow } from '../lib/exam';

let app: Record<string, unknown> | null = null;

const EXAM = {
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
  exam_on_limit: 'end' as const,
};

function reply(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

async function settle() {
  for (let i = 0; i < 6; i++) await tick();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

function setFullscreen(el: Element | null) {
  Object.defineProperty(document, 'fullscreenElement', { configurable: true, get: () => el });
}

afterEach(() => {
  if (app) unmount(app);
  app = null;
  closeWindow();
  document.body.innerHTML = '';
  sessionStorage.clear();
  setFullscreen(null);
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe('ExamCover in SEB (DR-1)', () => {
  it('skips the full-screen cover, exits-left badge and exit counting while keeping dev tools signs', async () => {
    vi.useFakeTimers();
    let focused = true;
    let hidden = false;
    setFullscreen(null);
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
    vi.spyOn(document, 'hasFocus').mockImplementation(() => focused);

    const exits: unknown[] = [];
    const signs: Array<Record<string, unknown>> = [];
    const flags: unknown[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
        if (url.endsWith('/exam/window')) return reply(200, { current: true });
        if (url.endsWith('/exam/exit')) {
          exits.push(body);
          return reply(200, { exits: exits.length, allowed: 2, ended: exits.length > 2 });
        }
        if (url.endsWith('/exam/sign')) {
          signs.push(body);
          return new Response(null, { status: 204 });
        }
        if (url.endsWith('/exam/flag')) {
          flags.push(body);
          return new Response(null, { status: 204 });
        }
        return reply(404, {});
      }),
    );

    const onleft = vi.fn();
    const onhide = vi.fn();
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ExamCover, {
      target,
      props: {
        api: '/api/contests/week-6',
        slug: 'week-6',
        exam: EXAM,
        initial: { exits: 0, allowed: 2, ended: false, exempt: false },
        fullscreen: false,
        panelMode: 'cover',
        onreturn: vi.fn(),
        onleft,
        onhide,
        inSEB: true,
      },
    });
    await vi.advanceTimersByTimeAsync(0);
    flushSync();

    expect(target.querySelector('dialog')).toBeNull();
    expect(target.textContent).not.toContain('You left full screen');
    expect(onleft).toHaveBeenLastCalledWith(null);
    expect(onhide).toHaveBeenLastCalledWith(false);

    // Even if fullscreen toggles, page hides, or focus blurs past grace, no exit or side-panel flag posts.
    setFullscreen(document.documentElement);
    document.dispatchEvent(new Event('fullscreenchange'));
    setFullscreen(null);
    document.dispatchEvent(new Event('fullscreenchange'));
    hidden = true;
    document.dispatchEvent(new Event('visibilitychange'));
    hidden = false;
    document.dispatchEvent(new Event('visibilitychange'));
    focused = false;
    window.dispatchEvent(new Event('blur'));
    await vi.advanceTimersByTimeAsync(BLUR_GRACE_MS + 1500);
    flushSync();

    expect(exits).toHaveLength(0);
    expect(flags).toHaveLength(0);
    expect(target.querySelector('dialog')).toBeNull();

    // Dev tools keys are still blocked and still post a devtools_key sign.
    const f12 = new KeyboardEvent('keydown', { key: 'F12', cancelable: true });
    window.dispatchEvent(f12);
    await vi.advanceTimersByTimeAsync(0);
    expect(f12.defaultPrevented).toBe(true);
    expect(signs).toHaveLength(1);
    expect(signs[0]).toMatchObject({ kind: 'devtools_key' });
    expect(signs[0].window_id).toBeTruthy();
  });

  it('keeps working without a full-screen cover across reload (sessionStorage kept) and SEB relaunch (sessionStorage cleared)', async () => {
    setFullscreen(null);
    let currentWindow = '';
    const windowPosts: Array<{ window_id: string; take_over: boolean }> = [];
    const exits: unknown[] = [];

    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = String(input);
        const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
        if (url.endsWith('/exam/window')) {
          const req = body as { window_id: string; take_over: boolean };
          windowPosts.push(req);
          if (currentWindow && currentWindow !== req.window_id && !req.take_over) {
            return reply(409, { error: { code: 'other_window', message: 'Other window' } });
          }
          currentWindow = req.window_id;
          return reply(200, { current: true });
        }
        if (url.endsWith('/exam/exit')) {
          exits.push(body);
          return reply(200, { exits: exits.length, allowed: 2, ended: false });
        }
        return reply(404, {});
      }),
    );

    const mountCover = () => {
      const target = document.createElement('div');
      document.body.append(target);
      app = mount(ExamCover, {
        target,
        props: {
          api: '/api/contests/week-6',
          slug: 'week-6',
          exam: EXAM,
          initial: { exits: 0, allowed: 2, ended: false, exempt: false },
          fullscreen: false,
          panelMode: 'flag',
          onreturn: vi.fn(),
          inSEB: true,
        },
      });
      return target;
    };

    // 1. First load inside SEB claims the window with no cover.
    let target = mountCover();
    await settle();
    expect(currentWindow).toBeTruthy();
    const firstWindow = currentWindow;
    expect(target.querySelector('dialog')).toBeNull();

    // 2. Reload inside SEB (sessionStorage preserved): reclaims same window with no cover.
    unmount(app!);
    app = null;
    document.body.innerHTML = '';
    target = mountCover();
    await settle();
    expect(currentWindow).toBe(firstWindow);
    expect(target.querySelector('dialog')).toBeNull();

    // 3. SEB relaunch (sessionStorage cleared): claims via "Use this window instead" and lands directly in workspace with no full-screen cover.
    unmount(app!);
    app = null;
    document.body.innerHTML = '';
    sessionStorage.clear();
    target = mountCover();
    await settle();
    expect(target.textContent).toContain('This exam is now open in another window.');
    const takeBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Use this window instead');
    expect(takeBtn).toBeDefined();
    takeBtn!.click();
    await settle();
    expect(currentWindow).not.toBe(firstWindow);
    expect(windowPosts.at(-1)).toEqual({ window_id: currentWindow, take_over: true });
    expect(target.querySelector('dialog')).toBeNull();
    expect(exits).toHaveLength(0);
  });

  it('still shows the ended dialog with plain SEB exit when ended is true inside SEB', async () => {
    setFullscreen(null);
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input).endsWith('/seb/exit')) return reply(200, { plain: true, secrets_gone: false });
        return reply(404, {});
      }),
    );

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ExamCover, {
      target,
      props: {
        api: '/api/contests/week-6',
        slug: 'week-6',
        exam: EXAM,
        initial: { exits: 3, allowed: 2, ended: true, exempt: false },
        fullscreen: false,
        onreturn: vi.fn(),
        inSEB: true,
      },
    });
    await settle();

    expect(target.querySelector('#exam-ended-title')?.textContent).toBe('Exam ended');
    expect([...target.querySelectorAll('button')].some((b) => b.textContent?.trim() === 'Leave Safe Exam Browser')).toBe(true);
    expect(target.querySelector('a[href="/"]')).toBeNull();
  });

  it('still enforces the full-screen cover outside SEB when non-exempt', async () => {
    setFullscreen(null);
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input).endsWith('/exam/window')) return reply(200, { current: true });
        return reply(404, {});
      }),
    );

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ExamCover, {
      target,
      props: {
        api: '/api/contests/week-6',
        slug: 'week-6',
        exam: EXAM,
        initial: { exits: 0, allowed: 2, ended: false, exempt: false },
        fullscreen: false,
        onreturn: vi.fn(),
        inSEB: false,
      },
    });
    await settle();

    expect(target.textContent).toContain('You left full screen.');
  });
});
