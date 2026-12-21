// @vitest-environment jsdom
// The exit box: renders nothing while the exam is running (no exit PIN),
// offers a plain "Leave Safe Exam Browser" button once the exam is over, and
// shows a closed notice without a button when secrets are cleared.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBExitPanel from './SEBExitPanel.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

function reply(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

async function settle() {
  for (let i = 0; i < 5; i++) await tick();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

describe('SEBExitPanel', () => {
  it('renders nothing while the exam is running', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, { plain: false, secrets_gone: false })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.querySelector('section')).toBeNull();
    expect(target.querySelector('input')).toBeNull();
    expect(target.querySelector('button')).toBeNull();
  });

  it('offers a plain exit with no PIN field once the exam is over and posts without a PIN', async () => {
    const posts: { url: string; body: BodyInit | null | undefined }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push({ url, body: init.body });
        return reply(403, { error: { code: 'exam_not_over', message: 'You cannot leave Safe Exam Browser while the exam is running.' } });
      }
      return reply(200, { plain: true, secrets_gone: false });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.querySelector('input')).toBeNull();
    expect(target.textContent).not.toMatch(/pin/i);
    const btn = target.querySelector<HTMLButtonElement>('button[type="submit"]');
    expect(btn?.textContent).toBe('Leave Safe Exam Browser');
    expect(btn?.disabled).toBe(false);
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    expect(posts).toHaveLength(1);
    expect(posts[0].url).toBe('/api/contests/dsa-midsem/seb/exit');
    expect(posts[0].body).toBeUndefined();
    expect(target.querySelector('[role="alert"]')?.textContent).toContain('cannot leave');
  });

  it('shows a closed notice without a button when contest secrets are cleared', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, { plain: true, secrets_gone: true })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.textContent).toContain('contest is closed');
    expect(target.querySelector('button')).toBeNull();
  });

  it('navigates to the quit URL on 200 and lets the student press Leave again after cancelling SEB confirmation', async () => {
    const loc = { href: 'http://localhost/contests/dsa-midsem' };
    vi.stubGlobal('location', loc);
    let postCount = 0;
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        postCount += 1;
        return reply(200, { quit_url: `https://exam.example/seb/quit/path-${postCount}`, plain: true });
      }
      return reply(200, { plain: true, secrets_gone: false });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();

    const btn = target.querySelector<HTMLButtonElement>('button[type="submit"]')!;
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();

    expect(postCount).toBe(1);
    expect(loc.href).toBe('https://exam.example/seb/quit/path-1');
    expect(target.textContent).toContain('Safe Exam Browser will ask you to confirm.');
    expect(btn.disabled).toBe(false);

    // Pressing again after cancelling SEB's prompt posts again and keeps the note visible.
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();

    expect(postCount).toBe(2);
    expect(loc.href).toBe('https://exam.example/seb/quit/path-2');
    expect(target.textContent).toContain('Safe Exam Browser will ask you to confirm.');
    expect(btn.disabled).toBe(false);
  });

  it('retries a few times while plain is false to recover from clock skew, then stops', async () => {
    vi.useFakeTimers();
    let calls = 0;
    vi.stubGlobal('fetch', vi.fn(async () => {
      calls += 1;
      return reply(200, { plain: calls >= 3, secrets_gone: false });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await vi.advanceTimersByTimeAsync(0);
    flushSync();
    expect(calls).toBe(1);
    expect(target.querySelector('section')).toBeNull();

    await vi.advanceTimersByTimeAsync(3500);
    flushSync();
    expect(calls).toBe(3);
    expect(target.querySelector('button[type="submit"]')?.textContent).toBe('Leave Safe Exam Browser');

    // Once plain is true, no further polling happens.
    await vi.advanceTimersByTimeAsync(10_000);
    expect(calls).toBe(3);
  });

  it('stops retrying after bounded attempts when plain stays false, shows fallback, and recovers on Check again', async () => {
    vi.useFakeTimers();
    let calls = 0;
    let plain = false;
    vi.stubGlobal('fetch', vi.fn(async () => {
      calls += 1;
      return reply(200, { plain, secrets_gone: false });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await vi.advanceTimersByTimeAsync(20_000);
    flushSync();
    expect(calls).toBe(4);
    expect(target.textContent).toContain('The exam is not marked over yet on the server.');
    const checkBtn = target.querySelector<HTMLButtonElement>('button');
    expect(checkBtn?.textContent).toBe('Check again');

    plain = true;
    checkBtn!.click();
    await vi.advanceTimersByTimeAsync(0);
    flushSync();
    expect(calls).toBe(5);
    expect(target.querySelector('button[type="submit"]')?.textContent).toBe('Leave Safe Exam Browser');
  });

  it('clears the confirmation note if a later Leave attempt fails', async () => {
    const loc = { href: 'http://localhost/contests/dsa-midsem' };
    vi.stubGlobal('location', loc);
    let postCount = 0;
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        postCount += 1;
        if (postCount === 1) return reply(200, { quit_url: 'https://exam.example/seb/quit/ok', plain: true });
        return reply(503, { error: { code: 'unavailable', message: 'Try again shortly.' } });
      }
      return reply(200, { plain: true, secrets_gone: false });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();

    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    expect(target.textContent).toContain('Safe Exam Browser will ask you to confirm.');

    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    expect(target.querySelector('[role="alert"]')?.textContent).toContain('Try again shortly.');
    expect(target.textContent).not.toContain('Safe Exam Browser will ask you to confirm.');
  });

  it('shows a visible error with Try again when loading fails, and recovers on retry', async () => {
    vi.useFakeTimers();
    let fail = true;
    let calls = 0;
    vi.stubGlobal('fetch', vi.fn(async () => {
      calls += 1;
      if (fail) {
        return reply(503, { error: { code: 'unavailable', message: 'The server could not check exit status.' } });
      }
      return reply(200, { plain: true, secrets_gone: false });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await vi.advanceTimersByTimeAsync(20_000);
    flushSync();

    const alert = target.querySelector('[role="alert"]');
    expect(alert?.textContent).toContain('could not check exit status');
    const retryBtn = target.querySelector<HTMLButtonElement>('button');
    expect(retryBtn?.textContent).toBe('Try again');
    const callsBeforeRetry = calls;

    fail = false;
    retryBtn!.click();
    await vi.advanceTimersByTimeAsync(0);
    flushSync();

    expect(calls).toBe(callsBeforeRetry + 1);
    expect(target.querySelector('[role="alert"]')).toBeNull();
    expect(target.querySelector('button[type="submit"]')?.textContent).toBe('Leave Safe Exam Browser');
  });
});
