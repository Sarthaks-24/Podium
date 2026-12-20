// @vitest-environment jsdom
// The exit box: a plain exit after the exam asks for nothing, a mid-exam exit
// sends the PIN, and a wrong PIN shows the server's words and no quit address.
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

function info(plain: boolean) {
  return { plain, state: 'none', blocked_for_s: 0, secrets_gone: false };
}

describe('SEBExitPanel', () => {
  it('asks for a PIN mid-exam and shows a wrong PIN as an error', async () => {
    const sent: unknown[] = [];
    vi.stubGlobal('fetch', vi.fn(async (_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(String(init.body)));
        return reply(403, { error: { code: 'exit_pin_wrong', message: 'That exit PIN is not right. Ask room staff for the current one.' } });
      }
      return reply(200, info(false));
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    const input = target.querySelector<HTMLInputElement>('#seb-exit-pin');
    expect(input).not.toBeNull();
    expect(target.querySelector<HTMLButtonElement>('button')?.disabled).toBe(true);
    input!.value = '123456';
    input!.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();
    expect(sent).toEqual([{ pin: '123456' }]);
    expect(target.querySelector('[role="alert"]')?.textContent).toContain('not right');
  });

  it('offers a plain exit with no PIN field once the exam is over', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => reply(200, info(true))));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBExitPanel, { target, props: { slug: 'dsa-midsem' } });
    await settle();
    expect(target.querySelector('#seb-exit-pin')).toBeNull();
    expect(target.textContent).toContain('you do not need a PIN');
    expect(target.querySelector<HTMLButtonElement>('button')?.disabled).toBe(false);
  });
});
