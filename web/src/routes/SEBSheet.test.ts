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
    expect(target.textContent).toContain('Needs attention or the Students list');
    expect(target.textContent).toContain('on the Live page');
    expect(target.textContent).not.toMatch(/exit pin|stuck list|console page/i);
    // Date letters must not be set in mono (MonoDigits only wraps digits).
    const timeMonoSpans = [...target.querySelectorAll('article > p.muted .mono')];
    expect(timeMonoSpans.length).toBeGreaterThan(0);
    expect(timeMonoSpans.every((el) => !/[A-Za-z]/.test(el.textContent ?? ''))).toBe(true);
  });

  it('offers Try again when opening the sheet fails and recovers on retry (DR-25)', async () => {
    let fail = true;
    vi.stubGlobal('fetch', vi.fn(async () => {
      if (fail) {
        return new Response(JSON.stringify({ error: { code: 'unavailable', message: 'Sheet unavailable.' } }), {
          status: 503,
          headers: { 'Content-Type': 'application/json' },
        });
      }
      return new Response(JSON.stringify({
        title: 'Midsem', slug: 'midsem', master_code: 'MC-1234-5678', starts_at: 1, ends_at: 2, reconnect_limit: 2,
      }), { status: 200, headers: { 'Content-Type': 'application/json' } });
    }));
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBSheet, { target, props: { id: 'c1' } });
    await settle();

    expect(target.textContent).toContain('Sheet unavailable.');
    const retry = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Try again');
    expect(retry).toBeTruthy();

    fail = false;
    retry!.click();
    await settle();
    expect(target.textContent).toContain('MC-1234-5678');
  });
});
