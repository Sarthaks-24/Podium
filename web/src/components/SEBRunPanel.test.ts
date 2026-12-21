// @vitest-environment jsdom
// The run password panel: checks the length before sending, sends the
// password once, clears it, and says when a run password is waiting.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBRunPanel from './SEBRunPanel.svelte';
import { CLEAR_MS, hush, regions } from '../lib/announce.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  hush();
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

function type(input: HTMLInputElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

describe('SEBRunPanel', () => {
  it('refuses a short run password without a request, then makes one', async () => {
    const calls: { url: string; body: unknown }[] = [];
    vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
      calls.push({ url, body: init?.body ? JSON.parse(String(init.body)) : null });
      if (url.endsWith('/seb/run')) return reply(200, { run: null });
      return reply(201, { made_at: Date.UTC(2026, 11, 20, 10, 1) });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    const input = target.querySelector<HTMLInputElement>('#seb-run-password')!;
    const form = target.querySelector('form')!;
    expect(input.classList.contains('input')).toBe(true);

    type(input, 'short');
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(target.querySelector('[role="alert"]')?.textContent).toBe('Use 8 to 128 characters.');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(input.getAttribute('aria-describedby')).toContain('seb-run-error');
    expect(calls.filter((c) => c.url.endsWith('/run-password'))).toHaveLength(0);

    type(input, 'long enough phrase');
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    const made = calls.filter((c) => c.url.endsWith('/run-password'));
    expect(made).toHaveLength(1);
    expect(made[0].body).toEqual({ password: 'long enough phrase' });
    expect(input.value).toBe('');
    expect(target.textContent).toContain('Run password made at');
    expect(target.querySelector('button[type="submit"]')?.textContent).toBe('Make a new run password');
  });

  it('says a run password is waiting after a reload and explains a used link', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, { run: { made_at: Date.UTC(2026, 11, 20, 10, 1), file_token: '', file_token_expires_at: 0, file_used: true } })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.textContent).toContain('Link used. If Safe Exam Browser did not open, make a new run password.');
    expect(target.querySelector('a[href^="sebs://"]')).toBeNull();
  });

  it('shows the sebs link with the file token and no direct file download', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/seb/run')) {
        return reply(200, { run: { made_at: Date.now(), file_token: 'tok_abc', file_token_expires_at: Date.now() + 600000 } });
      }
      return reply(404, {});
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    const link = target.querySelector<HTMLAnchorElement>('a[href^="sebs://"]');
    expect(link?.textContent).toBe('Open in Safe Exam Browser');
    expect(link?.getAttribute('href')).toMatch(/^sebs:\/\/[^/]+\/seb\/dsa-midsem\/file\/tok_abc\/contest\.seb$/);
    expect(target.querySelector('a[download]')).toBeNull();
  });

  it('drops the link and says it expired once the token runs out', async () => {
    vi.useFakeTimers();
    const base = Date.UTC(2026, 11, 20, 10, 0, 0);
    vi.setSystemTime(base);
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/seb/run')) {
        return reply(200, { run: { made_at: base, file_token: 'tok_abc', file_token_expires_at: base + 10 * 60_000 } });
      }
      return reply(404, {});
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await vi.advanceTimersByTimeAsync(0);
    flushSync();
    expect(target.querySelector('a[href^="sebs://"]')).not.toBeNull();
    await vi.advanceTimersByTimeAsync(10 * 60_000 - 1000);
    flushSync();
    expect(target.querySelector('a[href^="sebs://"]')).not.toBeNull();
    await vi.advanceTimersByTimeAsync(2000);
    flushSync();
    expect(target.querySelector('a[href^="sebs://"]')).toBeNull();
    expect(target.textContent).toContain('Link expired. If Safe Exam Browser did not open, make a new run password.');
  });

  it('in rejoin mode shows reconnects left and a Reopen link', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, {
      run: { made_at: Date.now(), file_token: 'tok_rejoin', file_token_expires_at: Date.now() + 600000 },
      reconnects_used: 1,
      reconnect_limit: 2,
      signed_in: true,
    })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem', mode: 'rejoin' } });
    await settle();
    expect(target.querySelector('h2')?.textContent).toBe('Rejoin in Safe Exam Browser');
    expect(target.textContent).toContain('1 of 2 reconnects left.');
    expect(target.querySelector('a[href^="sebs://"]')?.textContent).toBe('Reopen in Safe Exam Browser');
  });

  it('at 0 reconnects left tells the student to ask room staff and unlocks on Check again', async () => {
    let limit = 2;
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, {
      run: null,
      reconnects_used: 2,
      reconnect_limit: limit,
      signed_in: true,
    })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem', mode: 'rejoin' } });
    await settle();
    expect(target.textContent).toContain('0 of 2 reconnects left. Ask room staff.');
    expect(target.querySelector('#seb-run-password')).toBeNull();
    expect(target.querySelector('a[href^="sebs://"]')).toBeNull();

    limit = 3;
    const checkBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Check again')!;
    checkBtn.click();
    await settle();
    expect(target.textContent).toContain('1 of 3 reconnects left.');
    expect(target.querySelector('#seb-run-password')).not.toBeNull();
  });

  it('waits for initial /seb/run load before showing the form and still shows the form if /seb/run fails', async () => {
    let release!: (r: Response) => void;
    vi.stubGlobal('fetch', vi.fn(() => new Promise<Response>((r) => {
      release = r;
    })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    flushSync();
    expect(target.textContent).toContain('Checking Safe Exam Browser status');
    expect(target.querySelector('#seb-run-password')).toBeNull();

    release(reply(500, { error: { code: 'internal', message: 'Server error' } }));
    await settle();
    expect(target.querySelector('#seb-run-password')).not.toBeNull();
  });

  it('ignores a stale refresh response that settles after make() created a newer run', async () => {
    let runCalls = 0;
    let releaseStaleRefresh!: (r: Response) => void;
    const staleUsed = { made_at: Date.now() - 60_000, file_token: '', file_token_expires_at: 0, file_used: true };
    vi.stubGlobal('fetch', vi.fn((url: string) => {
      if (url.endsWith('/seb/run')) {
        runCalls++;
        if (runCalls === 1) return Promise.resolve(reply(200, { run: staleUsed }));
        return new Promise<Response>((r) => {
          releaseStaleRefresh = r;
        });
      }
      return Promise.resolve(reply(201, {
        made_at: Date.now(),
        file_token: 'tok_fresh',
        file_token_expires_at: Date.now() + 600_000,
      }));
    }));

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.textContent).toContain('Link used.');

    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
    await settle();
    expect(runCalls).toBe(2);

    const input = target.querySelector<HTMLInputElement>('#seb-run-password')!;
    const form = target.querySelector('form')!;
    type(input, 'fresh-password-99');
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();

    expect(target.querySelector<HTMLAnchorElement>('a[href^="sebs://"]')?.getAttribute('href')).toContain('tok_fresh');

    releaseStaleRefresh(reply(200, { run: staleUsed }));
    await settle();

    expect(target.querySelector<HTMLAnchorElement>('a[href^="sebs://"]')?.getAttribute('href')).toContain('tok_fresh');
    expect(target.textContent).not.toContain('Link used.');
  });

  it('announces run password creation, link used, and link expired via polite()', async () => {
    vi.useFakeTimers();
    const base = Date.UTC(2026, 11, 20, 10, 1);
    vi.setSystemTime(base);
    let serverRun: Record<string, unknown> | null = null;
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/seb/run')) return reply(200, { run: serverRun });
      const made = {
        made_at: base,
        file_token: 'tok_live',
        file_token_expires_at: Date.now() + 600_000,
      };
      serverRun = made;
      return reply(201, made);
    }));

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await vi.advanceTimersByTimeAsync(0);
    flushSync();

    const input = target.querySelector<HTMLInputElement>('#seb-run-password')!;
    const form = target.querySelector('form')!;
    type(input, 'announce-password-1');
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await vi.advanceTimersByTimeAsync(CLEAR_MS);
    flushSync();
    expect(regions.polite).toContain('Run password made at');

    // Transition open -> used on tab return.
    serverRun = { made_at: base, file_token: '', file_token_expires_at: 0, file_used: true };
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(CLEAR_MS);
    flushSync();
    expect(regions.polite).toBe('Link used. If Safe Exam Browser did not open, make a new run password.');

    // Transition used -> open (via make) -> expired on tab return.
    type(input, 'announce-password-2');
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await vi.advanceTimersByTimeAsync(0);
    flushSync();
    serverRun = { made_at: base + 60_000, file_token: '', file_token_expires_at: 0, file_expired: true };
    document.dispatchEvent(new Event('visibilitychange'));
    await vi.advanceTimersByTimeAsync(CLEAR_MS);
    flushSync();
    expect(regions.polite).toBe('Link expired. If Safe Exam Browser did not open, make a new run password.');
  });

  it('moves focus to the open link after make() succeeds', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/seb/run')) return reply(200, { run: null });
      return reply(201, {
        made_at: Date.now(),
        file_token: 'tok_focus',
        file_token_expires_at: Date.now() + 600_000,
      });
    }));

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();

    const input = target.querySelector<HTMLInputElement>('#seb-run-password')!;
    const submitBtn = target.querySelector<HTMLButtonElement>('form.make button[type="submit"]')!;
    const form = target.querySelector('form')!;
    type(input, 'focus-password-1');
    submitBtn.focus();
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();

    const link = target.querySelector<HTMLAnchorElement>('a[href^="sebs://"]');
    expect(link).not.toBeNull();
    expect(document.activeElement).toBe(link);
  });

  it('shows an error alert when Check again fails at 0 reconnects and hides fake counts on initial rejoin error (DR-22)', async () => {
    let fail = true;
    vi.stubGlobal('fetch', vi.fn(async () => {
      if (fail) return reply(503, { error: { code: 'unavailable', message: 'Status check failed.' } });
      return reply(200, { run: null, reconnects_used: 2, reconnect_limit: 2, signed_in: true });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem', mode: 'rejoin' } });
    await settle();

    // Initial failure must not display hardcoded "2 of 2 reconnects left."
    expect(target.textContent).not.toContain('reconnects left');
    expect(target.querySelector('[role="alert"]')?.textContent).toContain('Status check failed.');

    // Recover to 0 reconnects left, then fail Check again.
    fail = false;
    const retryInitial = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Check again')!;
    retryInitial.click();
    await settle();
    expect(target.textContent).toContain('0 of 2 reconnects left. Ask room staff.');
    expect(target.querySelector('[role="alert"]')).toBeNull();

    fail = true;
    const checkAgain = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Check again')!;
    checkAgain.click();
    await settle();
    expect(target.querySelector('[role="alert"]')?.textContent).toContain('Status check failed.');
  });
});
