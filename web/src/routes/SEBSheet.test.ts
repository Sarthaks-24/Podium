// @vitest-environment jsdom
// The organiser sheet: outage step first with the read-out, then the crash
// steps, and the two sentences about relaunches and the master code limit.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBSheet from './SEBSheet.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
});

async function settle() {
  for (let i = 0; i < 5; i++) await tick();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

describe('SEBSheet', () => {
  it('lists the outage step first, then the crash steps, with the relaunch and master code limits', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify({
      title: 'Midsem', slug: 'midsem', master_code: 'MC-1234-5678', starts_at: 1, ends_at: 2, reconnect_limit: 2,
    }), { status: 200, headers: { 'Content-Type': 'application/json' } })));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBSheet, { target, props: { id: 'c1' } });
    await settle();
    const heads = [...target.querySelectorAll('h3')].map((h) => h.textContent);
    expect(heads[0]).toBe('Master code');
    expect(heads[1]).toBe('Server or Wi-Fi is down');
    expect(heads[2]).toContain('crashed or was closed');
    const firstStep = target.querySelector('article ol li')?.textContent ?? '';
    expect(firstStep).toBe('Read out the master code to the room.');
    expect(target.textContent).toContain('red screen');
    expect(target.textContent).toContain('Type the master code yourself');
    expect(target.textContent).toContain('Anyone who learns it can quit Safe Exam Browser or unlock a relaunch.');
    expect(target.textContent).toContain('It shows as dots when typed.');
    expect(target.textContent).toContain('Podium detects relaunches by flag and does not prevent them.');
    expect(target.textContent).not.toMatch(/exit pin/i);
  });
});
