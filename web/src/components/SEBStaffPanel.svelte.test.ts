// @vitest-environment jsdom
// The reworked staff exam dashboard (v3.0.0 stage H4): state line, organiser
// sheet button, contest controls menu, needs-attention strip with polite live
// count, unified students table with filters, search, reveal countdown + hide,
// primary action + More menu, and merged flags table.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBStaffPanel from './SEBStaffPanel.svelte';
import { serverClock } from '../lib/clock';
import { UNUSED_FOR_MS, type ExamStudentRow, type UnifiedFlag } from '../lib/seb';
import { refreshTicker } from '../lib/ticker.svelte';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
  serverClock.offset = 0;
  serverClock.rtt = Number.POSITIVE_INFINITY;
  refreshTicker();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function settle() {
  for (let i = 0; i < 4; i++) await tick();
  flushSync();
}

function makeStudents(now: number): ExamStudentRow[] {
  return [
    {
      user_id: 7,
      name: 'Asha Rao',
      email: 'asha@college.edu',
      state: 'not_started',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: {
        user_id: 7,
        name: 'Asha Rao',
        email: 'asha@college.edu',
        made_at: now - UNUSED_FOR_MS - 60_000,
        used_at: null,
        ended_at: null,
        has_password: true,
        key_unverified: false,
        seb_version: '3.8',
        live: false,
        last_seen_at: null,
        login_wait_s: 0,
        reconnects_used: 2,
        reconnect_limit: 2,
      },
    },
    {
      user_id: 8,
      name: 'Bilal Khan',
      email: 'bilal@college.edu',
      state: 'in',
      exits: 1,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 1,
      run: {
        user_id: 8,
        name: 'Bilal Khan',
        email: 'bilal@college.edu',
        made_at: now - 30 * 60_000,
        used_at: now - 25 * 60_000,
        ended_at: null,
        has_password: false,
        key_unverified: true,
        seb_version: '3.8',
        live: false,
        last_seen_at: now - 120_000,
        login_wait_s: 0,
        reconnects_used: 1,
        reconnect_limit: 2,
      },
    },
    {
      user_id: 9,
      name: 'Chen Wu',
      email: 'chen@college.edu',
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: {
        user_id: 9,
        name: 'Chen Wu',
        email: 'chen@college.edu',
        made_at: now - 30 * 60_000,
        used_at: now - 28 * 60_000,
        ended_at: null,
        has_password: false,
        key_unverified: false,
        seb_version: '3.8',
        live: true,
        last_seen_at: now - 5_000,
        login_wait_s: 0,
        reconnects_used: 0,
        reconnect_limit: 2,
      },
    },
    {
      user_id: 10,
      name: 'Divya Nair',
      email: 'divya@college.edu',
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: true,
      pending_flags: 0,
      run: null,
    },
  ];
}

function makeFlags(now: number): UnifiedFlag[] {
  return [
    {
      key: 'seb-5',
      source: 'seb',
      id: 5,
      user_id: 8,
      name: 'Bilal Khan',
      email: 'bilal@college.edu',
      at: now - 60_000,
      what: 'Safe Exam Browser settings do not match',
      detail: 'Config Key mismatch',
      state: 'pending',
      auto: false,
      reviewer: 'None',
      reason: '',
    },
    {
      key: 'exam-101',
      source: 'exam',
      id: 101,
      user_id: 10,
      name: 'Divya Nair',
      email: 'divya@college.edu',
      at: now - 120_000,
      what: 'Side panel',
      detail: '1120 x 900 on 1440 x 900',
      state: 'declined',
      auto: true,
      reviewer: 'Auto',
      reason: '',
    },
  ];
}

function mountPanel(overrides: Record<string, unknown> = {}) {
  const now = Date.now();
  const target = document.createElement('div');
  document.body.append(target);
  const actions: string[] = [];
  const props = $state({
    id: '4',
    contestTitle: 'Week 6 contest',
    contestState: 'live',
    examMode: true,
    examLimit: 3,
    sebRequired: true,
    sebTurnedOff: false,
    keyUnverified: 1,
    outsideSEB: 0,
    masterConfirmedAt: null as number | null,
    masterConfirmedBy: '',
    isAdmin: false,
    students: makeStudents(now),
    flags: makeFlags(now),
    flagsError: '',
    contestControls: [
      { label: 'Turn off SEB for everyone', danger: true, onselect: () => actions.push('turn-off') },
      { label: 'Switch to record only', onselect: () => actions.push('on-limit') },
    ],
    onaction: (action: string, s: ExamStudentRow) => actions.push(`${action}:${s.user_id}`),
    onraise: async (s: ExamStudentRow) => {
      actions.push(`raise:${s.user_id}`);
    },
    onreveal: async (s: ExamStudentRow) => {
      actions.push(`reveal:${s.user_id}`);
      return { password: 'hunter-two-words', visible_for_s: 60 };
    },
    onreviewflag: (f: UnifiedFlag, mode: 'approve' | 'decline' | 'edit') => actions.push(`flag:${f.key}:${mode}`),
    onretryflags: () => actions.push('retry-flags'),
    onconfirmmaster: async () => {
      actions.push('confirm-master');
    },
    ...overrides,
  });
  app = mount(SEBStaffPanel, { target, props });
  return { target, props, actions };
}

describe('SEBStaffPanel (H4 exam dashboard)', () => {
  it('shows the state line, Organiser sheet link, Contest controls menu and plain copy', async () => {
    const { target } = mountPanel();
    await settle();
    expect(target.textContent).toContain('3 in the exam, 2 need help, 1 flag waiting');
    const sheetLink = target.querySelector<HTMLAnchorElement>('a[href="/admin/contests/4/seb-sheet"]');
    expect(sheetLink?.textContent?.trim()).toBe('Organiser sheet');
    expect(target.textContent).toContain('Safe Exam Browser settings do not match');
    expect(target.textContent).not.toMatch(/config key|heartbeats|exit pin/i);
    expect(target.textContent).not.toMatch(/\bsigns\b/i);
    // Turn off SEB is inside Contest controls, not an exposed top-level button.
    const controlsBtn = [...target.querySelectorAll('button')].find((b) => b.textContent?.includes('Contest controls'));
    expect(controlsBtn).toBeTruthy();
  });

  it('renders the needs-attention strip with a polite live count and hides healthy students from it', async () => {
    const { target } = mountPanel();
    await settle();
    const strip = target.querySelector('[aria-labelledby="exam-attention-heading"]');
    expect(strip).toBeTruthy();
    const live = [...target.querySelectorAll('[aria-live="polite"]')].find((el) => /need(s)? attention/i.test(el.textContent ?? ''));
    expect(live?.textContent).toContain('2 students need attention');
    expect(strip?.textContent).toContain('2 students need attention');
    expect(strip?.textContent).toContain('Asha Rao');
    expect(strip?.textContent).toContain('Bilal Khan');
    expect(strip?.textContent).not.toContain('Chen Wu');
    expect(strip?.textContent).not.toContain('Divya Nair');
  });

  it('lists every student in one table sorted needs-attention first, and supports filter chips and search', async () => {
    const { target } = mountPanel();
    await settle();
    const studentsTable = target.querySelector('table[data-table="students"]')!;
    const names = () => [...studentsTable.querySelectorAll('tbody th[scope="row"]')].map((el) => el.childNodes[0].textContent?.trim());
    expect(names()).toEqual(['Asha Rao', 'Bilal Khan', 'Chen Wu', 'Divya Nair']);

    // Filter to Browser mode
    const browserChip = [...target.querySelectorAll<HTMLButtonElement>('button[aria-pressed]')].find((b) => b.textContent?.trim() === 'Browser mode')!;
    browserChip.click();
    await settle();
    expect(names()).toEqual(['Divya Nair']);

    // Filter back to All and search by email
    const allChip = [...target.querySelectorAll<HTMLButtonElement>('button[aria-pressed]')].find((b) => b.textContent?.trim() === 'All')!;
    allChip.click();
    await settle();
    const search = target.querySelector<HTMLInputElement>('input[type="search"]')!;
    search.value = 'chen@';
    search.dispatchEvent(new Event('input', { bubbles: true }));
    await settle();
    expect(names()).toEqual(['Chen Wu']);
  });

  it('reveals a run password with focus, polite announce, 60 s countdown, and a Hide button', async () => {
    const { target, props } = mountPanel();
    await settle();
    const studentsTable = target.querySelector('table[data-table="students"]')!;
    const showBtn = [...studentsTable.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Show'))!;
    showBtn.click();
    await settle();
    const secret = target.querySelector<HTMLElement>('.secret')!;
    expect(secret.textContent).toBe('hunter-two-words');
    expect(secret.getAttribute('tabindex')).toBe('-1');
    expect(target.textContent).toMatch(/60 s|59 s/);
    const hideBtn = [...studentsTable.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Hide'))!;
    expect(hideBtn).toBeTruthy();
    hideBtn.click();
    await settle();
    expect(target.querySelector('.secret')).toBeNull();

    // Clears revealed secret if contest changes
    const showAgain = [...studentsTable.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Show'))!;
    showAgain.click();
    await settle();
    expect(target.querySelector('.secret')).toBeTruthy();
    props.id = '5';
    await settle();
    expect(target.querySelector('.secret')).toBeNull();
  });

  it('merges exam and SEB flags into one table with links to student rows and the footer note', async () => {
    const { target } = mountPanel();
    await settle();
    const flagsTable = target.querySelector('table[data-table="flags"]')!;
    expect(flagsTable.textContent).toContain('Bilal Khan');
    expect(flagsTable.textContent).toContain('Divya Nair');
    expect(flagsTable.querySelector('a[href="#student-row-8"]')).toBeTruthy();
    expect(target.textContent).toContain('A flag is evidence for staff, never a verdict.');
  });

  it('covers every needs-attention rule and updates the polite live count', async () => {
    const now = Date.now();
    const mkRun = (id: number, name: string, over: Record<string, unknown> = {}) => ({
      user_id: id,
      name,
      email: `${name.toLowerCase().replace(' ', '.')}@college.edu`,
      made_at: now - 2 * 60_000,
      used_at: now - 60_000,
      ended_at: null,
      has_password: false,
      key_unverified: false,
      seb_version: '3.10',
      live: true,
      last_seen_at: now - 10_000,
      login_wait_s: 0,
      reconnects_used: 0,
      reconnect_limit: 2,
      ...over,
    });
    const mkStudent = (id: number, name: string, over: Partial<ExamStudentRow> = {}): ExamStudentRow => ({
      user_id: id,
      name,
      email: `${name.toLowerCase().replace(' ', '.')}@college.edu`,
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: null,
      ...over,
    });
    const students: ExamStudentRow[] = [
      // Live but 0 reconnects left
      mkStudent(1, 'Esha Das', { run: mkRun(1, 'Esha Das', { reconnects_used: 2, reconnect_limit: 2 }) }),
      // Signal lost
      mkStudent(2, 'Farhan Ali', { run: mkRun(2, 'Farhan Ali', { live: false, last_seen_at: now - 120_000 }) }),
      // Never signed in after 10 minutes
      mkStudent(3, 'Gita Sen', { state: 'not_started', run: mkRun(3, 'Gita Sen', { used_at: null, live: false, last_seen_at: null, made_at: now - UNUSED_FOR_MS - 10_000 }) }),
      // Freshly made password (under 10 minutes) - should NOT need attention
      mkStudent(4, 'Hari Nair', { state: 'not_started', run: mkRun(4, 'Hari Nair', { used_at: null, live: false, last_seen_at: null, made_at: now - 60_000 }) }),
      // Pending flag only
      mkStudent(5, 'Isha Roy', { pending_flags: 1, run: mkRun(5, 'Isha Roy') }),
    ];

    const { target, props, actions } = mountPanel({ students, flags: [] });
    await settle();
    const strip = target.querySelector('[aria-labelledby="exam-attention-heading"]')!;
    const live = [...target.querySelectorAll('[aria-live="polite"]')].find((el) => /need(s)? attention/i.test(el.textContent ?? ''));
    expect(live?.textContent).toContain('4 students need attention');
    expect(strip.textContent).toContain('Esha Das');
    expect(strip.textContent).toContain('0 of 2 reconnects left.');
    expect(strip.textContent).toContain('Farhan Ali');
    expect(strip.textContent).toContain('No signal since');
    expect(strip.textContent).toContain('Gita Sen');
    expect(strip.textContent).toContain('Isha Roy');
    expect(strip.textContent).not.toContain('Hari Nair');

    // Primary action for 0 reconnects is Give one more reconnect
    const raiseBtn = [...strip.querySelectorAll('button')].find((b) => b.textContent?.includes('Give one more reconnect for Esha Das'))!;
    expect(raiseBtn).toBeTruthy();
    raiseBtn.click();
    await settle();
    expect(actions).toContain('raise:1');

    // Removing an attention item updates the polite live count
    props.students = students.filter((s) => s.user_id !== 5);
    await settle();
    expect(live?.textContent).toContain('3 students need attention');
  });

  it('shows the pre-start master code checklist before a SEB contest starts and confirms in one click (H7)', async () => {
    const confirmed: number[] = [];
    const { target, props } = mountPanel({
      contestState: 'upcoming',
      masterConfirmedAt: null,
      masterConfirmedBy: '',
      onconfirmmaster: async () => {
        confirmed.push(1);
      },
    });
    await settle();
    const box = target.querySelector('[aria-labelledby="exam-checklist-heading"]');
    expect(box).toBeTruthy();
    expect(box?.querySelector('a[href="/admin/contests/4/seb-sheet"]')).toBeTruthy();
    const btn = [...(box?.querySelectorAll('button') ?? [])].find((b) => b.textContent?.trim() === 'I have the master code');
    expect(btn).toBeTruthy();
    btn?.click();
    await settle();
    expect(confirmed).toHaveLength(1);

    // Once confirmed, shows who confirmed and hides the confirm button.
    props.masterConfirmedAt = Date.now();
    props.masterConfirmedBy = 'arjun.mehta@college.edu';
    await settle();
    expect(box?.textContent).toContain('Master code confirmed by arjun.mehta@college.edu');
    expect([...(box?.querySelectorAll('button') ?? [])].find((b) => b.textContent?.trim() === 'I have the master code')).toBeUndefined();

    // Hidden once the contest starts, or when SEB is off.
    props.contestState = 'live';
    await settle();
    expect(target.querySelector('[aria-labelledby="exam-checklist-heading"]')).toBeNull();

    props.contestState = 'upcoming';
    props.sebTurnedOff = true;
    await settle();
    expect(target.querySelector('[aria-labelledby="exam-checklist-heading"]')).toBeNull();
  });

  it('reveals and counts down a run password using server clock even when browser clock is skewed', async () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-12-21T10:00:00Z'));
    // Browser clock 2 minutes behind the server: Date.now() + 60s would already be in the past vs ticker.now.
    serverClock.offset = 120_000;
    refreshTicker();

    const { target } = mountPanel();
    await settle();
    const studentsTable = target.querySelector('table[data-table="students"]')!;
    const showBtn = [...studentsTable.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Show'))!;
    showBtn.click();
    await settle();

    expect(target.querySelector('.secret')?.textContent).toBe('hunter-two-words');
    expect(target.textContent).toContain('60 s');
    vi.advanceTimersByTime(5_000);
    await settle();
    expect(target.textContent).toContain('55 s');

    // Browser clock 2 minutes ahead of the server: countdown must still decrement instead of sticking at 60 s.
    const hideBtn = [...studentsTable.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Hide'))!;
    hideBtn.click();
    await settle();
    serverClock.offset = -120_000;
    refreshTicker();
    const showAgain = [...studentsTable.querySelectorAll('button')].find((b) => b.textContent?.startsWith('Show'))!;
    showAgain.click();
    await settle();
    expect(target.textContent).toContain('60 s');
    vi.advanceTimersByTime(5_000);
    await settle();
    expect(target.textContent).toContain('55 s');
  });

  it('keeps one persistent aria-live node for the needs-attention count across 0 and non-zero transitions', async () => {
    const now = Date.now();
    const healthy: ExamStudentRow = {
      user_id: 9,
      name: 'Chen Wu',
      email: 'chen@college.edu',
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: {
        user_id: 9,
        name: 'Chen Wu',
        email: 'chen@college.edu',
        made_at: now - 30 * 60_000,
        used_at: now - 28 * 60_000,
        ended_at: null,
        has_password: false,
        key_unverified: false,
        seb_version: '3.8',
        live: true,
        last_seen_at: now - 5_000,
        login_wait_s: 0,
        reconnects_used: 0,
        reconnect_limit: 2,
      },
    };
    const stuck: ExamStudentRow = {
      ...healthy,
      user_id: 8,
      name: 'Bilal Khan',
      email: 'bilal@college.edu',
      run: { ...healthy.run!, user_id: 8, name: 'Bilal Khan', email: 'bilal@college.edu', live: false, last_seen_at: now - 120_000 },
    };

    const { target, props } = mountPanel({ students: [healthy], flags: [] });
    await settle();

    const findAttentionLive = () =>
      [...target.querySelectorAll('[aria-live="polite"]')].filter((el) => /need(s)? attention/i.test(el.textContent ?? ''));

    const initial = findAttentionLive();
    expect(initial).toHaveLength(1);
    const liveNode = initial[0];
    expect(liveNode.textContent?.trim()).toBe('0 students need attention');

    props.students = [healthy, stuck];
    await settle();
    const nonZero = findAttentionLive();
    expect(nonZero).toHaveLength(1);
    expect(nonZero[0]).toBe(liveNode);
    expect(liveNode.textContent?.trim()).toBe('1 student needs attention');

    props.students = [healthy];
    await settle();
    const backToZero = findAttentionLive();
    expect(backToZero).toHaveLength(1);
    expect(backToZero[0]).toBe(liveNode);
    expect(liveNode.textContent?.trim()).toBe('0 students need attention');
  });

  it('shows urgent attention reasons alongside the settings-mismatch note in the status cell', async () => {
    const now = Date.now();
    const mismatchOnly: ExamStudentRow = {
      user_id: 11,
      name: 'Farah Ali',
      email: 'farah@college.edu',
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: {
        user_id: 11,
        name: 'Farah Ali',
        email: 'farah@college.edu',
        made_at: now - 30 * 60_000,
        used_at: now - 28 * 60_000,
        ended_at: null,
        has_password: false,
        key_unverified: true,
        seb_version: '3.8',
        live: true,
        last_seen_at: now - 5_000,
        login_wait_s: 0,
        reconnects_used: 0,
        reconnect_limit: 2,
      },
    };
    const { target } = mountPanel({ students: [...makeStudents(now), mismatchOnly] });
    await settle();
    const studentsTable = target.querySelector('table[data-table="students"]')!;
    const bilalRow = [...studentsTable.querySelectorAll('tbody tr')].find((tr) => tr.textContent?.includes('Bilal Khan'))!;
    const statusCell = bilalRow.querySelector('.cell-status')!;
    const text = statusCell.textContent ?? '';
    expect(text).toContain('No signal since');
    expect(text).toContain('Safe Exam Browser settings do not match');
    expect(text.indexOf('No signal since')).toBeLessThan(text.indexOf('Safe Exam Browser settings do not match'));

    const farahRow = [...studentsTable.querySelectorAll('tbody tr')].find((tr) => tr.textContent?.includes('Farah Ali'))!;
    const farahText = farahRow.querySelector('.cell-status')?.textContent ?? '';
    expect(farahText.match(/Safe Exam Browser settings do not match/g)).toHaveLength(1);
  });

  it('hides the pre-start checklist automatically when the ticking clock passes startsAt', async () => {
    vi.useFakeTimers();
    const t0 = new Date('2026-12-21T10:00:00Z').getTime();
    vi.setSystemTime(t0);
    refreshTicker();

    const { target } = mountPanel({
      contestState: 'upcoming',
      startsAt: t0 + 3_000,
      masterConfirmedAt: null,
    });
    await settle();
    expect(target.querySelector('[aria-labelledby="exam-checklist-heading"]')).not.toBeNull();

    vi.advanceTimersByTime(3_500);
    await settle();
    expect(target.querySelector('[aria-labelledby="exam-checklist-heading"]')).toBeNull();
  });

  it('clears active filter when revealing a run password from Needs attention or jumping via student link (DR-19)', async () => {
    const now = Date.now();
    // Asha has an unused run password with login_wait_s > 0 so Needs attention offers Show run password.
    const students = makeStudents(now).map((s) =>
      s.user_id === 7
        ? { ...s, run: { ...s.run!, reconnects_used: 0, reconnect_limit: 2, login_wait_s: 15 } }
        : s,
    );
    const { target } = mountPanel({ students });
    await settle();

    // Filter the Students table to "In SEB" so Asha Rao (user 7) is filtered out.
    const inSebChip = [...target.querySelectorAll<HTMLButtonElement>('button[aria-pressed]')].find((b) => b.textContent?.trim() === 'In SEB')!;
    inSebChip.click();
    await settle();
    expect(target.querySelector('#student-row-7')).toBeNull();

    // Click "Show run password" for Asha in Needs attention.
    const strip = target.querySelector('[aria-labelledby="exam-attention-heading"]')!;
    const revealBtn = [...strip.querySelectorAll('button')].find((b) => b.textContent?.includes('Show run password for Asha Rao'))!;
    expect(revealBtn).toBeTruthy();
    revealBtn.click();
    await settle();

    const secret = target.querySelector<HTMLElement>('#seb-secret-7');
    expect(secret?.textContent).toBe('hunter-two-words');
    expect(document.activeElement).toBe(secret);

    // Filter to Browser mode (hiding Bilal, user 8) and click Bilal's link in Flags.
    const browserChip = [...target.querySelectorAll<HTMLButtonElement>('button[aria-pressed]')].find((b) => b.textContent?.trim() === 'Browser mode')!;
    browserChip.click();
    await settle();
    expect(target.querySelector('#student-row-8')).toBeNull();

    const flagsTable = target.querySelector('table[data-table="flags"]')!;
    const bilalLink = flagsTable.querySelector<HTMLAnchorElement>('a[href="#student-row-8"]')!;
    bilalLink.click();
    await settle();

    const bilalRow = target.querySelector<HTMLElement>('#student-row-8');
    expect(bilalRow).not.toBeNull();
    expect(document.activeElement).toBe(bilalRow);
  });

  it('tracks busy state per student and does not leak a reveal timer after unmount (DR-24)', async () => {
    vi.useFakeTimers();
    const setTimeoutSpy = vi.spyOn(globalThis, 'setTimeout');
    let resolveA!: () => void;
    let resolveB!: () => void;
    let resolveReveal!: (v: { password: string; visible_for_s: number }) => void;

    const now = Date.now();
    const mkStudent = (id: number, name: string): ExamStudentRow => ({
      user_id: id,
      name,
      email: `${name.toLowerCase()}@college.edu`,
      state: 'in',
      exits: 0,
      allowed: 3,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: {
        user_id: id,
        name,
        email: `${name.toLowerCase()}@college.edu`,
        made_at: now - 30 * 60_000,
        used_at: now - 25 * 60_000,
        ended_at: null,
        has_password: id === 1,
        key_unverified: false,
        seb_version: '3.10',
        live: true,
        last_seen_at: now - 5_000,
        login_wait_s: 0,
        reconnects_used: 2,
        reconnect_limit: 2,
      },
    });
    const students = [mkStudent(1, 'Alice'), mkStudent(2, 'Bob')];
    let raiseCalls = 0;

    const { target } = mountPanel({
      students,
      flags: [],
      onraise: (s: ExamStudentRow) => {
        raiseCalls++;
        return new Promise<void>((res) => {
          if (s.user_id === 1) resolveA = res;
          else resolveB = res;
        });
      },
      onreveal: () =>
        new Promise<{ password: string; visible_for_s: number }>((res) => {
          resolveReveal = res;
        }),
    });
    await settle();

    const strip = target.querySelector('[aria-labelledby="exam-attention-heading"]')!;
    const btnA = [...strip.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Alice'))!;
    const btnB = [...strip.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.includes('Bob'))!;

    btnA.click();
    btnB.click();
    await settle();
    expect(btnA.disabled).toBe(true);
    expect(btnB.disabled).toBe(true);

    // Finishing Alice must leave Bob disabled until Bob finishes.
    resolveA();
    await settle();
    expect(btnA.disabled).toBe(false);
    expect(btnB.disabled).toBe(true);
    btnB.click();
    expect(raiseCalls).toBe(2);

    resolveB();
    await settle();
    expect(btnB.disabled).toBe(false);

    // Start a reveal, unmount while in flight, then resolve: no 60 s hide timer may be scheduled.
    const table = target.querySelector('table[data-table="students"]')!;
    const showBtn = [...table.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.startsWith('Show'))!;
    showBtn.click();
    await settle();
    const timeoutsBeforeUnmount = setTimeoutSpy.mock.calls.length;
    unmount(app!);
    app = null;

    resolveReveal({ password: 'late-password', visible_for_s: 60 });
    await settle();
    expect(setTimeoutSpy.mock.calls.length).toBe(timeoutsBeforeUnmount);
  });

  it('shows voluntarily finished student as Finished, out of Needs attention, with Let back in in More menu', async () => {
    const now = Date.now();
    const finishedStudent: ExamStudentRow = {
      user_id: 21,
      name: 'Meera Patel',
      email: 'meera@college.edu',
      state: 'finished',
      exits: 0,
      allowed: 2,
      last_exit_at: 0,
      signs: 0,
      ended: true,
      ended_at: now - 5_000,
      exempt: false,
      seb_browser_mode: false,
      pending_flags: 0,
      run: {
        user_id: 21,
        name: 'Meera Patel',
        email: 'meera@college.edu',
        made_at: now - 30 * 60_000,
        used_at: now - 25 * 60_000,
        ended_at: null,
        has_password: false,
        key_unverified: false,
        seb_version: '3.10.3',
        live: false,
        last_seen_at: now - 5_000,
        login_wait_s: 0,
        reconnects_used: 0,
        reconnect_limit: 2,
      },
    };
    const { target, actions } = mountPanel({ students: [finishedStudent], flags: [] });
    await settle();

    expect(target.textContent).toContain('0 in the exam, 0 need help, 0 flags waiting');
    expect(target.querySelector('[aria-labelledby="exam-attention-heading"]')).toBeNull();
    const table = target.querySelector('table[data-table="students"]')!;
    expect(table.textContent).toContain('Finished');

    const moreBtn = target.querySelector<HTMLButtonElement>('#student-more-21')!;
    expect(moreBtn).toBeTruthy();
    moreBtn.click();
    await settle();
    const letBackItem = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) => b.textContent?.trim() === 'Let back in');
    expect(letBackItem).toBeTruthy();
    letBackItem!.click();
    await settle();
    expect(actions).toContain('let-back:21');
  });
});
