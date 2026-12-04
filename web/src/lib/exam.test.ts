import { afterEach, describe, expect, it, vi } from 'vitest';
import { closeWindow, isDevToolsKey, openWindow, RESEND_MS } from './exam';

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
});
