// @vitest-environment jsdom
// ContestEditor exam and Safe Exam Browser settings (stage H1): one exam
// section with "Where students sit it", browser-only options hidden under SEB,
// saving SEB turns exam mode on, and no separate Safe Exam Browser fieldset.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import { CLEAR_MS, hush, regions } from '../lib/announce.svelte';
import { session } from '../lib/session.svelte';
import ContestEditor from './ContestEditor.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
  session.user = undefined;
  hush();
  vi.unstubAllGlobals();
});

function reply(body: unknown, status = 200): Response {
  if (status === 204) return new Response(null, { status: 204 });
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

async function settle() {
  for (let i = 0; i < 6; i++) await tick();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

function baseContest(overrides: Record<string, unknown> = {}) {
  const now = Date.now();
  const starts = now + 3_600_000;
  return {
    id: 4,
    slug: 'midsem',
    title: 'Midsem',
    description_md: '',
    starts_at: starts,
    ends_at: starts + 7_200_000,
    close_at: starts + 7_200_000,
    freeze_minutes: 0,
    published: false,
    practice_after_end: true,
    min_gap_s: 30,
    max_per_problem: 15,
    unlimited_submissions: false,
    languages: ['cpp17'],
    honour_text: '',
    default_honour_text: 'Default honour',
    hold_reveal: false,
    audience: 'everyone',
    contact_email: '',
    locked_code: 'shown',
    graded: false,
    flag_policy: 'review',
    panel_mode: 'flag',
    full_screen: false,
    count_focus: false,
    block_paste: false,
    block_copy: false,
    exam_mode: false,
    exam_exit_limit: 3,
    exam_on_limit: 'end',
    seb_required: false,
    seb_settings: { block_vm: true, allow_second_screen: false, allow_external_clipboard: false },
    seb_settings_version: 1,
    seb_master_frozen_at: null,
    state: 'upcoming',
    archived: false,
    paused: false,
    extended_minutes: 0,
    editorial_md: '',
    editorial_published: false,
    revealed_at: null,
    problems: [],
    judge_last_claim_at: null,
    unanswered: 0,
    server_now: now,
    ...overrides,
  };
}

function mockEditorFetch(initial: Record<string, unknown>) {
  let current = baseContest(initial);
  const puts: Record<string, unknown>[] = [];
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = typeof input === 'string' ? input : input.toString();
    const method = init?.method ?? 'GET';
    if (url === '/api/admin/contests/4' && method === 'GET') return reply(current);
    if (url === '/api/admin/contests/4' && method === 'PUT') {
      const body = JSON.parse(String(init?.body ?? '{}')) as Record<string, unknown>;
      puts.push(body);
      current = { ...current, ...body };
      return reply(current);
    }
    if (url === '/api/admin/problems') return reply({ problems: [] });
    if (url === '/api/admin/contests/4/organisers') return reply({ organisers: [], can_edit: false, server_now: Date.now() });
    return reply({ error: { code: 'not_found', message: `unmocked ${method} ${url}` } }, 404);
  });
  vi.stubGlobal('fetch', fetchMock);
  return { puts, fetchMock };
}

describe('ContestEditor stage H1', () => {
  it('merges SEB into the exam section, hides browser-only options under SEB, and saves exam_mode with SEB', async () => {
    session.user = {
      id: 1,
      email: 'owner@college.edu',
      name: 'Owner',
      avatar_url: '',
      role: 'owner',
      theme: '',
      verdicts: '',
      editor_colours: 'night',
      theme_custom: null,
      leaderboards_hidden: false,
      keep_mode: 'nobody',
      remembered: false,
    };
    const { puts } = mockEditorFetch({});
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ContestEditor, { target, props: { id: '4' } });
    await settle();

    // Open Advanced.
    const details = target.querySelector('details#advanced') as HTMLDetailsElement;
    details.open = true;
    flushSync();

    // No separate Safe Exam Browser fieldset remains.
    const legends = [...target.querySelectorAll('fieldset > legend')].map((el) => el.textContent?.trim());
    expect(legends).toContain('Exam options');
    expect(legends).not.toContain('Safe Exam Browser');

    // Enable exam mode: shows "Where students sit it" with Browser selected and browser-only fields visible.
    const examBox = [...target.querySelectorAll('input[type="checkbox"]')].find((el) =>
      el.closest('label')?.textContent?.includes('Exam mode'),
    ) as HTMLInputElement;
    examBox.checked = true;
    examBox.dispatchEvent(new Event('change', { bubbles: true }));
    await settle();

    expect(puts.at(-1)).toEqual({ exam_mode: true });
    expect(target.textContent).toContain('Where students sit it');
    expect(target.querySelector('#f-exam_exit_limit')).not.toBeNull();
    expect(target.querySelector('#f-exam_on_limit')).not.toBeNull();
    expect(target.querySelector('#f-panel_mode')).not.toBeNull();

    // Select Safe Exam Browser: sends exam_mode + seb_required and hides browser-only options.
    const sebRadio = target.querySelector('input[type="radio"][name="exam_where"][value="seb"]') as HTMLInputElement;
    expect(sebRadio).not.toBeNull();
    sebRadio.checked = true;
    sebRadio.dispatchEvent(new Event('change', { bubbles: true }));
    await settle();

    expect(puts.at(-1)).toEqual({ exam_mode: true, seb_required: true });
    expect(target.querySelector('#f-exam_exit_limit')).toBeNull();
    expect(target.querySelector('#f-exam_on_limit')).toBeNull();
    expect(target.querySelector('#f-panel_mode')).toBeNull();
    expect(target.querySelector('#f-flag_policy')).not.toBeNull();
    expect(target.textContent).toContain('Block virtual machines');

    // Turning off exam mode clears seb_required in the same save.
    examBox.checked = false;
    examBox.dispatchEvent(new Event('change', { bubbles: true }));
    await settle();
    expect(puts.at(-1)).toEqual({ exam_mode: false, seb_required: false });
  });
});

describe('ContestEditor stage H5', () => {
  it('lets the organiser set a custom master code before download, validates locally, and never shows the code in the editor', async () => {
    session.user = {
      id: 1,
      email: 'owner@college.edu',
      name: 'Owner',
      avatar_url: '',
      role: 'owner',
      theme: '',
      verdicts: '',
      editor_colours: 'night',
      theme_custom: null,
      leaderboards_hidden: false,
      keep_mode: 'nobody',
      remembered: false,
    };
    const masterPuts: Record<string, unknown>[] = [];
    const current = baseContest({ exam_mode: true, seb_required: true, seb_master_frozen_at: null });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input.toString();
        const method = init?.method ?? 'GET';
        if (url === '/api/admin/contests/4' && method === 'GET') return reply(current);
        if (url === '/api/admin/contests/4/seb/master-code' && method === 'PUT') {
          masterPuts.push(JSON.parse(String(init?.body ?? '{}')) as Record<string, unknown>);
          return reply(null, 204);
        }
        if (url === '/api/admin/problems') return reply({ problems: [] });
        if (url === '/api/admin/contests/4/organisers') return reply({ organisers: [], can_edit: false, server_now: Date.now() });
        return reply({ error: { code: 'not_found', message: `unmocked ${method} ${url}` } }, 404);
      }),
    );

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ContestEditor, { target, props: { id: '4' } });
    await settle();

    const details = target.querySelector('details#advanced') as HTMLDetailsElement;
    details.open = true;
    flushSync();

    // No "Show master code" button; links to the organiser sheet instead.
    expect(target.textContent).not.toContain('Show master code');
    const sheetLink = target.querySelector('a[href="/admin/contests/4/seb-sheet"]');
    expect(sheetLink).not.toBeNull();

    const input = target.querySelector('#f-seb_master_code') as HTMLInputElement;
    expect(input).not.toBeNull();
    const saveBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Save master code') as HTMLButtonElement;
    expect(saveBtn).not.toBeNull();

    // Too short: rejected without calling the server.
    input.value = 'ABCD2345';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    saveBtn.click();
    await settle();
    expect(masterPuts).toHaveLength(0);
    expect(target.querySelector('#f-seb_master_code-error')?.textContent).toContain('at least 10');

    // Look-alike character: rejected without calling the server.
    input.value = 'EXAM-2345-0000';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    saveBtn.click();
    await settle();
    expect(masterPuts).toHaveLength(0);
    expect(target.querySelector('#f-seb_master_code-error')?.textContent).toContain('0, 1, I or O');

    // Valid custom code: sent with PUT, then input cleared so the editor does not show it.
    input.value = 'DESK-2345-WXYZ';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();
    saveBtn.click();
    await settle();
    expect(masterPuts).toEqual([{ master_code: 'DESK-2345-WXYZ' }]);
    expect(input.value).toBe('');
    expect(target.textContent).toContain('Open the organiser sheet to view it.');
  });

  it('hides the custom master code input once frozen by the first download', async () => {
    session.user = {
      id: 1,
      email: 'owner@college.edu',
      name: 'Owner',
      avatar_url: '',
      role: 'owner',
      theme: '',
      verdicts: '',
      editor_colours: 'night',
      theme_custom: null,
      leaderboards_hidden: false,
      keep_mode: 'nobody',
      remembered: false,
    };
    mockEditorFetch({ exam_mode: true, seb_required: true, seb_master_frozen_at: Date.now() - 1000 });
    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ContestEditor, { target, props: { id: '4' } });
    await settle();

    const details = target.querySelector('details#advanced') as HTMLDetailsElement;
    details.open = true;
    flushSync();

    expect(target.querySelector('#f-seb_master_code')).toBeNull();
    expect(target.textContent).toContain('fixed because the contest file has been downloaded');
    expect(target.querySelector('a[href="/admin/contests/4/seb-sheet"]')).not.toBeNull();
  });

  it('on 409 seb_master_frozen refreshes contest without wiping form edits, announces, and keeps focus', async () => {
    session.user = {
      id: 1,
      email: 'owner@college.edu',
      name: 'Owner',
      avatar_url: '',
      role: 'owner',
      theme: '',
      verdicts: '',
      editor_colours: 'night',
      theme_custom: null,
      leaderboards_hidden: false,
      keep_mode: 'nobody',
      remembered: false,
    };
    let current: Record<string, unknown> = baseContest({
      exam_mode: true,
      seb_required: true,
      seb_master_frozen_at: null,
      description_md: 'Original notes',
    });
    let contestGets = 0;
    let problemGets = 0;
    const frozenMsg = 'The master code is fixed after the first contest file download.';
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === 'string' ? input : input.toString();
        const method = init?.method ?? 'GET';
        if (url === '/api/admin/contests/4' && method === 'GET') {
          contestGets++;
          return reply(current);
        }
        if (url === '/api/admin/contests/4/seb/master-code' && method === 'PUT') {
          current = { ...current, seb_master_frozen_at: Date.now() };
          return reply({ error: { code: 'seb_master_frozen', message: frozenMsg } }, 409);
        }
        if (url === '/api/admin/problems') {
          problemGets++;
          return reply({ problems: [] });
        }
        if (url === '/api/admin/contests/4/organisers') return reply({ organisers: [], can_edit: false, server_now: Date.now() });
        return reply({ error: { code: 'not_found', message: `unmocked ${method} ${url}` } }, 404);
      }),
    );

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(ContestEditor, { target, props: { id: '4' } });
    await settle();

    const details = target.querySelector('details#advanced') as HTMLDetailsElement;
    details.open = true;
    flushSync();

    // Unsaved edit inside the autosave pause must survive a 409 seb_master_frozen refresh.
    const desc = target.querySelector('#f-description_md') as HTMLTextAreaElement;
    desc.value = 'Unsaved organiser note';
    desc.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();

    const input = target.querySelector('#f-seb_master_code') as HTMLInputElement;
    input.value = 'DESK-2345-WXYZ';
    input.dispatchEvent(new Event('input', { bubbles: true }));
    flushSync();

    const saveBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Save master code') as HTMLButtonElement;
    saveBtn.focus();
    saveBtn.click();
    await settle();
    await new Promise((r) => setTimeout(r, CLEAR_MS + 30));

    expect(contestGets).toBe(2);
    expect(problemGets).toBe(1);
    expect(desc.value).toBe('Unsaved organiser note');
    expect(target.querySelector('#f-seb_master_code')).toBeNull();
    expect(target.textContent).toContain('fixed because the contest file has been downloaded');
    expect(regions.polite).toBe(frozenMsg);
    expect(document.activeElement).toBe(target.querySelector('#seb-sheet-link'));
  });
});
