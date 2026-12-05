import { afterEach, describe, expect, it, vi } from 'vitest';
import { claimWindow, closeWindow, isDevToolsKey, openWindow, RESEND_MS } from './exam';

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
