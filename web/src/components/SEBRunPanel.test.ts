// @vitest-environment jsdom
// The run password panel: checks the length before sending, sends the
// password once, clears it, and says when a run password is waiting.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBRunPanel from './SEBRunPanel.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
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

    type(input, 'short');
    form.dispatchEvent(new Event('submit', { cancelable: true }));
    await settle();
    expect(target.querySelector('[role="alert"]')?.textContent).toBe('Use 8 to 128 characters.');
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

  it('says a run password is waiting after a reload', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, { run: { made_at: Date.UTC(2026, 11, 20, 10, 1), file_token: '', file_token_expires_at: 0 } })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.textContent).toContain('Run password made at');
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
  it('drops the link and says it has expired once the token runs out', async () => {
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url.endsWith('/seb/run')) {
        return reply(200, { run: { made_at: Date.now(), file_token: 'tok_abc', file_token_expires_at: Date.now() + 1100 } });
      }
      return reply(404, {});
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBRunPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.querySelector('a[href^="sebs://"]')).not.toBeNull();
    await new Promise((r) => setTimeout(r, 2300));
    await settle();
    expect(target.querySelector('a[href^="sebs://"]')).toBeNull();
    expect(target.textContent).toContain('used or has expired');
  });
});
