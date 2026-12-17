// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  claimWindow,
  closeWindow,
  isDevToolsKey,
  isNarrowed,
  NARROW_SETTLE_MS,
  NARROW_THRESHOLD,
  openWindow,
  RESEND_MS,
  watchExam,
} from './exam';
import type { PanelMode } from './contests';

const key = (o: Partial<Parameters<typeof isDevToolsKey>[0]>) => ({ key: '', code: '', ctrlKey: false, metaKey: false, shiftKey: false, altKey: false, ...o });

describe('isDevToolsKey', () => {
  it('blocks F12 and the dev tools chords', () => {
    expect(isDevToolsKey(key({ key: 'F12' }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyI', ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyJ', ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyC', ctrlKey: true, shiftKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyU', ctrlKey: true }))).toBe(true);
    expect(isDevToolsKey(key({ code: 'KeyI', metaKey: true, altKey: true }))).toBe(true);
  });
  it('leaves ordinary editing keys alone', () => {
    expect(isDevToolsKey(key({ code: 'KeyC', ctrlKey: true }))).toBe(false);
    expect(isDevToolsKey(key({ code: 'KeyI', ctrlKey: true }))).toBe(false);
    expect(isDevToolsKey(key({ code: 'KeyU' }))).toBe(false);
    expect(isDevToolsKey(key({ key: 'F11' }))).toBe(false);
  });
});

describe('openWindow', () => {
  afterEach(() => {
    closeWindow();
    sessionStorage.clear();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('retries initial window claim after a transient network error', async () => {
    vi.useFakeTimers();
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockRejectedValueOnce(new TypeError('network down'))
      .mockResolvedValueOnce(new Response(JSON.stringify({ current: true }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchMock);

    const p = openWindow('/api/contests/week-6', 'week-6');
    await vi.advanceTimersByTimeAsync(RESEND_MS);
    await expect(p).resolves.toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('posts no old or empty window id when claimWindow runs after closeWindow', async () => {
    const fetchMock = vi
      .fn<typeof fetch>()
      .mockResolvedValue(new Response(JSON.stringify({ current: true }), { status: 200, headers: { 'Content-Type': 'application/json' } }));
    vi.stubGlobal('fetch', fetchMock);

    await expect(openWindow('/api/contests/week-6', 'week-6')).resolves.toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1);

    closeWindow();
    await expect(claimWindow('/api/contests/week-6', false)).resolves.toBe(true);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('waits for openWindow before claimWindow posts', async () => {
    let release!: () => void;
    const firstDone = new Promise<void>((r) => {
      release = r;
    });
    const bodies: Array<{ window_id: string; take_over: boolean }> = [];
    const fetchMock = vi.fn<typeof fetch>(async (_input, init) => {
      const body = JSON.parse(String(init?.body ?? '{}')) as { window_id: string; take_over: boolean };
      bodies.push(body);
      if (bodies.length === 1) await firstDone;
      return new Response(JSON.stringify({ current: true }), { status: 200, headers: { 'Content-Type': 'application/json' } });
    });
    vi.stubGlobal('fetch', fetchMock);

    const openP = openWindow('/api/contests/week-6', 'week-6');
    const claimP = claimWindow('/api/contests/week-6', false);
    await Promise.resolve();
    expect(bodies).toHaveLength(1);
    release();
    await expect(openP).resolves.toBe(true);
    await expect(claimP).resolves.toBe(true);
    expect(bodies).toHaveLength(2);
    expect(bodies[0].window_id).toBeTruthy();
    expect(bodies[1].window_id).toBe(bodies[0].window_id);
  });
});

function setGeometry(opts: { fullscreen: boolean; innerW: number; innerH: number; screenW: number; screenH: number }) {
  Object.defineProperty(document, 'fullscreenElement', { configurable: true, get: () => (opts.fullscreen ? document.documentElement : null) });
  Object.defineProperty(window, 'innerWidth', { configurable: true, value: opts.innerW });
  Object.defineProperty(window, 'innerHeight', { configurable: true, value: opts.innerH });
  Object.defineProperty(window, 'screen', {
    configurable: true,
    value: { width: opts.screenW, height: opts.screenH },
  });
}

describe('isNarrowed', () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it('detects a 320 px side panel across standard, scaled and ultrawide screens', () => {
    // 1920 x 1080 with 320 px panel -> 1600 x 1080
    setGeometry({ fullscreen: true, innerW: 1600, innerH: 1080, screenW: 1920, screenH: 1080 });
    expect(isNarrowed()).toBe(true);
    // 2560 x 1440 at 125% zoom -> CSS screen 2048 x 1152, minus 320 px panel -> 1728 x 1152
    setGeometry({ fullscreen: true, innerW: 1728, innerH: 1152, screenW: 2048, screenH: 1152 });
    expect(isNarrowed()).toBe(true);
    // 2560 x 1440 at 150% zoom -> CSS screen 1707 x 960, minus 320 px panel -> 1387 x 960
    setGeometry({ fullscreen: true, innerW: 1387, innerH: 960, screenW: 1707, screenH: 960 });
    expect(isNarrowed()).toBe(true);
    // 3440 x 1440 ultrawide with 320 px panel -> 3120 x 1440
    setGeometry({ fullscreen: true, innerW: 3120, innerH: 1440, screenW: 3440, screenH: 1440 });
    expect(isNarrowed()).toBe(true);
  });

  it('is false for full width at 80 to 200 percent zoom, shorter pages and outside full screen', () => {
    for (const zoom of [0.8, 1.0, 1.25, 1.5, 2.0]) {
      const w = Math.round(1920 / zoom);
      const h = Math.round(1080 / zoom);
      setGeometry({ fullscreen: true, innerW: w, innerH: h, screenW: 1920, screenH: 1080 });
      expect(isNarrowed()).toBe(false);
    }
    // Shorter page (on-screen keyboard or bottom dock) increases innerWidth/innerHeight above screen ratio.
    setGeometry({ fullscreen: true, innerW: 1920, innerH: 700, screenW: 1920, screenH: 1080 });
    expect(isNarrowed()).toBe(false);
    // Outside full screen.
    setGeometry({ fullscreen: false, innerW: 1200, innerH: 1080, screenW: 1920, screenH: 1080 });
    expect(isNarrowed()).toBe(false);
  });

  it('obeys the threshold boundary at +-0.001', () => {
    const screenW = 1000;
    const screenH = 1000;
    setGeometry({ fullscreen: true, innerW: Math.round((NARROW_THRESHOLD - 0.001) * 1000), innerH: 1000, screenW, screenH });
    expect(isNarrowed()).toBe(true);
    setGeometry({ fullscreen: true, innerW: Math.round((NARROW_THRESHOLD + 0.001) * 1000), innerH: 1000, screenW, screenH });
    expect(isNarrowed()).toBe(false);
  });
});

describe('watchExam narrowing and flags', () => {
  afterEach(() => {
    closeWindow();
    sessionStorage.clear();
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  function setupBrowser(opts: { fullscreen: boolean; innerW: number; innerH: number; screenW: number; screenH: number; focused?: boolean; hidden?: boolean }) {
    let focused = opts.focused ?? true;
    let hidden = opts.hidden ?? false;
    setGeometry(opts);
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden });
    vi.spyOn(document, 'hasFocus').mockImplementation(() => focused);
    return {
      setFocused(v: boolean) {
        focused = v;
        window.dispatchEvent(new Event(v ? 'focus' : 'blur'));
      },
      setHidden(v: boolean) {
        hidden = v;
        document.dispatchEvent(new Event('visibilitychange'));
      },
    };
  }

  it('posts one flag with geometry at 1,000 ms, nothing at 999 ms, and never calls recordExit or onhidden', async () => {
    vi.useFakeTimers();
    setupBrowser({ fullscreen: true, innerW: 1920, innerH: 1080, screenW: 1920, screenH: 1080 });
    const flagBodies: Array<Record<string, unknown>> = [];
    const exitBodies: Array<Record<string, unknown>> = [];
    const fetchMock = vi.fn<typeof fetch>(async (input, init) => {
      const url = String(input);
      const body = init?.body ? (JSON.parse(String(init.body)) as Record<string, unknown>) : {};
      if (url.endsWith('/exam/window')) return new Response(JSON.stringify({ current: true }), { status: 200 });
      if (url.endsWith('/exam/flag')) {
        flagBodies.push(body);
        return new Response(null, { status: 204 });
      }
      if (url.endsWith('/exam/exit')) {
        exitBodies.push(body);
        return new Response(JSON.stringify({ exits: 1, allowed: 3, ended: false }), { status: 200 });
      }
      return new Response(null, { status: 204 });
    });
    vi.stubGlobal('fetch', fetchMock);
    await openWindow('/api/contests/week-6', 'week-6');

    const onexit = vi.fn();
    const onhidden = vi.fn();
    const onRaw = vi.fn();
    const onNarrowed = vi.fn();
    let mode: PanelMode = 'flag';
    const stop = watchExam('/api/contests/week-6', onexit, onhidden, {
      getPanelMode: () => mode,
      onRawNarrowed: onRaw,
      onNarrowed,
    });

    // Narrow the viewport (side panel opens).
    setGeometry({ fullscreen: true, innerW: 1600, innerH: 1080, screenW: 1920, screenH: 1080 });
    window.dispatchEvent(new Event('resize'));
    expect(onRaw).toHaveBeenLastCalledWith(true);

    // At 500 ms, a poll/resize must not postpone the flag past 1,000 ms.
    await vi.advanceTimersByTimeAsync(500);
    window.dispatchEvent(new Event('resize'));
    await vi.advanceTimersByTimeAsync(NARROW_SETTLE_MS - 501);
    expect(flagBodies).toHaveLength(0);
    expect(onNarrowed).not.toHaveBeenCalledWith(true);

    // At 1,000 ms, one flag posts with geometry; no exit, no onhidden.
    await vi.advanceTimersByTimeAsync(1);
    expect(onNarrowed).toHaveBeenLastCalledWith(true);
    expect(flagBodies).toHaveLength(1);
    expect(flagBodies[0]).toMatchObject({ kind: 'side_panel', page_w: 1600, page_h: 1080, screen_w: 1920, screen_h: 1080 });
    expect(exitBodies).toHaveLength(0);
    expect(onexit).not.toHaveBeenCalled();
    expect(onhidden).not.toHaveBeenCalled();

    // Flipping panelMode to 'off' mid-run clears narrowed immediately on next check/poll.
    mode = 'off';
    await vi.advanceTimersByTimeAsync(1000);
    expect(onRaw).toHaveBeenLastCalledWith(false);
    expect(onNarrowed).toHaveBeenLastCalledWith(false);
    stop();
  });

  it('posts one flag when full screen starts already narrowed, and keeps isAway independent of narrowed', async () => {
    vi.useFakeTimers();
    const browser = setupBrowser({ fullscreen: true, innerW: 1600, innerH: 1080, screenW: 1920, screenH: 1080 });
    const urls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async (input) => {
        const url = String(input);
        urls.push(url);
        if (url.endsWith('/exam/window')) return new Response(JSON.stringify({ current: true }), { status: 200 });
        if (url.endsWith('/exam/exit')) return new Response(JSON.stringify({ exits: 1, allowed: 3, ended: false }), { status: 200 });
        return new Response(null, { status: 204 });
      }),
    );
    await openWindow('/api/contests/week-6', 'week-6');

    const onexit = vi.fn();
    const onhidden = vi.fn();
    const stop = watchExam('/api/contests/week-6', onexit, onhidden, {
      getPanelMode: () => 'cover',
    });

    // Already narrowed at start: flag fires after NARROW_SETTLE_MS with no exit.
    await vi.advanceTimersByTimeAsync(NARROW_SETTLE_MS);
    expect(urls.filter((u) => u.endsWith('/exam/flag'))).toHaveLength(1);
    expect(urls.filter((u) => u.endsWith('/exam/exit'))).toHaveLength(0);

    // Losing focus while narrowed still records one exit through the untouched isAway path.
    browser.setFocused(false);
    await vi.advanceTimersByTimeAsync(300);
    expect(urls.filter((u) => u.endsWith('/exam/exit'))).toHaveLength(1);
    expect(onexit).toHaveBeenCalledTimes(1);
    expect(onhidden).toHaveBeenCalledTimes(1);
    stop();
  });

  it('does nothing when panelMode is off, and retries flag posts on 5xx while stopping on 4xx', async () => {
    vi.useFakeTimers();
    setupBrowser({ fullscreen: true, innerW: 1600, innerH: 1080, screenW: 1920, screenH: 1080 });
    let flagCalls = 0;
    vi.stubGlobal(
      'fetch',
      vi.fn<typeof fetch>(async (input) => {
        const url = String(input);
        if (url.endsWith('/exam/window')) return new Response(JSON.stringify({ current: true }), { status: 200 });
        if (url.endsWith('/exam/flag')) {
          flagCalls++;
          if (flagCalls === 1) return new Response(null, { status: 503 });
          return new Response(null, { status: 422 });
        }
        return new Response(null, { status: 204 });
      }),
    );
    await openWindow('/api/contests/week-6', 'week-6');

    // Mode off: no flags, no callbacks.
    const onRawOff = vi.fn();
    const onNarrowedOff = vi.fn();
    const stopOff = watchExam('/api/contests/week-6', vi.fn(), vi.fn(), {
      getPanelMode: () => 'off',
      onRawNarrowed: onRawOff,
      onNarrowed: onNarrowedOff,
    });
    await vi.advanceTimersByTimeAsync(3000);
    expect(flagCalls).toBe(0);
    expect(onRawOff).not.toHaveBeenCalledWith(true);
    expect(onNarrowedOff).not.toHaveBeenCalledWith(true);
    stopOff();

    // Mode flag: 503 retries after RESEND_MS, then 422 stops retries.
    const stopOn = watchExam('/api/contests/week-6', vi.fn(), vi.fn(), { getPanelMode: () => 'flag' });
    await vi.advanceTimersByTimeAsync(NARROW_SETTLE_MS);
    expect(flagCalls).toBe(1);
    await vi.advanceTimersByTimeAsync(RESEND_MS);
    expect(flagCalls).toBe(2);
    await vi.advanceTimersByTimeAsync(RESEND_MS * 3);
    expect(flagCalls).toBe(2);
    stopOn();
  });
});
