// @vitest-environment jsdom
// The reworked staff exam dashboard (v3.0.0 stage H4): state line, organiser
// sheet button, contest controls menu, needs-attention strip with polite live
// count, unified students table with filters, search, reveal countdown + hide,
// primary action + More menu, and merged flags table.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBStaffPanel from './SEBStaffPanel.svelte';
import { UNUSED_FOR_MS, type ExamStudentRow, type UnifiedFlag } from '../lib/seb';

let app: Record<string, unknown> | null = null;

afterEach(() => {
  if (app) unmount(app);
  app = null;
  document.body.innerHTML = '';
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
    const live = strip?.querySelector('[aria-live="polite"]');
    expect(live?.textContent).toContain('2 students need attention');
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
    expect(strip.querySelector('[aria-live="polite"]')?.textContent).toContain('4 students need attention');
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
    expect(strip.querySelector('[aria-live="polite"]')?.textContent).toContain('3 students need attention');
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
});
