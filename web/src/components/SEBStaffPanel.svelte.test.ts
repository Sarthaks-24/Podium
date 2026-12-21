// @vitest-environment jsdom
// The staff SEB panel: reloads when the parent bumps reload, announces a
// reveal and moves focus to it, and clears the reveal when the contest changes.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBStaffPanel from './SEBStaffPanel.svelte';

let app: Record<string, unknown> | null = null;

class FakeEventSource {
  onerror: (() => void) | null = null;
  onopen: (() => void) | null = null;
  addEventListener() {}
  removeEventListener() {}
  close() {}
}

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
});

function reply(body: unknown): Response {
  return new Response(JSON.stringify(body), { status: 200, headers: { 'Content-Type': 'application/json' } });
}

async function settle() {
  for (let i = 0; i < 5; i++) await tick();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

const run = {
  user_id: 7,
  name: 'Asha Rao',
  email: 'asha@college.edu',
  made_at: 1,
  used_at: null,
  ended_at: null,
  has_password: true,
  key_unverified: false,
  seb_version: '3.8',
  live: false,
  last_seen_at: null,
  login_wait_s: 0,
  reconnects_used: 0,
  reconnect_limit: 2,
};
const overview = { seb_required: true, turned_off: false, settings_version: 1, runs: [run], key_unverified: 0, flags: [], outside_seb: 0 };

function setup(extra: (url: string, init?: RequestInit) => Response | null = () => null) {
  const urls: string[] = [];
  vi.stubGlobal('EventSource', FakeEventSource);
  vi.stubGlobal('fetch', vi.fn(async (url: string, init?: RequestInit) => {
    urls.push(`${init?.method ?? 'GET'} ${url}`);
    return extra(url, init) ?? reply(overview);
  }));
  return urls;
}

describe('SEBStaffPanel', () => {
  it('loads again when the parent bumps reload', async () => {
    const urls = setup();
    const target = document.createElement('div');
    document.body.append(target);
    const props = $state({ id: 'c1', browserMode: 0, onbrowsermode: () => {}, reload: 0 });
    app = mount(SEBStaffPanel, { target, props });
    await settle();
    const first = urls.filter((u) => u === 'GET /api/admin/contests/c1/seb').length;
    props.reload = 1;
    await settle();
    expect(urls.filter((u) => u === 'GET /api/admin/contests/c1/seb').length).toBe(first + 1);
  });

  it('announces a reveal, focuses the value and clears it when the contest changes', async () => {
    setup((_url, init) => (init?.method === 'POST' ? reply({ password: 'hunter-two-words', visible_for_s: 30 }) : null));
    const target = document.createElement('div');
    document.body.append(target);
    const props = $state({ id: 'c1', browserMode: 0, onbrowsermode: () => {}, reload: 0 });
    app = mount(SEBStaffPanel, { target, props });
    await settle();
    const button = [...target.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Show run password'))!;
    button.click();
    await settle();
    const secret = target.querySelector<HTMLElement>('.secret')!;
    expect(secret.textContent).toBe('hunter-two-words');
    expect(secret.getAttribute('tabindex')).toBe('-1');
    expect(secret.getAttribute('aria-live')).toBeNull();
    expect(target.querySelector('[role="status"]')?.textContent).toBe('Run password shown');
    expect(target.textContent).not.toMatch(/exit pin/i);
    props.id = 'c2';
    await settle();
    expect(target.querySelector('.secret')).toBeNull();
  });
});
