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
});
