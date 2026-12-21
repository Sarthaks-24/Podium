<!--
  ContestExam: the organiser's Exam and Safe Exam Browser page for one contest,
  at /admin/contests/{id}/exam (lazy, staff only, linked from the Exam tab).
  Owns the single live refresh source for the page (SSE LiveSubscription plus
  one 15 s fallback timer), loads exam attempts, exam flags, and SEB state
  together, merges them into one student list and one flags list for
  SEBStaffPanel, and runs the reason dialogs for staff actions. Every action
  asks for a reason of 10 to 500 characters that staff read.

  Props: `id`, the contest number from the route.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import ContestAdminNav from '../components/ContestAdminNav.svelte';
  import Dialog from '../components/Dialog.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PageState from '../components/PageState.svelte';
  import SEBStaffPanel, { type StudentAction } from '../components/SEBStaffPanel.svelte';
  import { ApiError, errorText, getJSON, isSignedOut, sendJSON } from '../lib/api';
  import type { AdminContest, ExamFlag, FlagPolicy, PanelMode } from '../lib/contests';
  import { setTitle } from '../lib/head';
  import { loader } from '../lib/loader.svelte';
  import { RequestSequence } from '../lib/requestSequence';
  import { administers, organises } from '../lib/roles';
  import { routeTitle } from '../lib/routing';
  import {
    SEB_STAFF_EVENTS,
    sebEventForContest,
    sebFlagText,
    type ExamStudentRow,
    type SEBOverview,
    type SEBRun,
    type UnifiedFlag,
  } from '../lib/seb';
  import { session } from '../lib/session.svelte';
  import { LiveSubscription } from '../lib/stream';
  import { showToast } from '../lib/toast.svelte';

  interface ExamStudentAPI {
    user_id: number;
    name: string;
    email: string;
    state?: 'not_started' | 'in' | 'ended_early' | 'banned' | 'finished';
    exits: number;
    allowed: number;
    last_exit_at: number;
    signs: number;
    ended: boolean;
    ended_at: number;
    exempt: boolean;
    seb_browser_mode?: boolean;
  }

  interface ExamData {
    exam_mode: boolean;
    limit: number;
    on_limit: 'end' | 'record';
    panel_mode?: PanelMode;
    flag_policy?: FlagPolicy;
    max_flags?: number;
    seb_required?: boolean;
    seb_turned_off?: boolean;
    seb_turned_off_reason?: string;
    seb_turned_off_at?: number | null;
    seb_settings_version?: number;
    students: ExamStudentAPI[];
  }

  interface FlagsData {
    flags: ExamFlag[];
    total: number;
  }

  type DialogAction =
    | StudentAction
    | 'on-limit'
    | 'panel-mode'
    | 'flag-approve'
    | 'flag-decline'
    | 'flag-edit'
    | 'seb-turn-off'
    | 'seb-turn-on'
    | 'seb-email-lookup';

  const PANEL_MODES: readonly { value: PanelMode; label: string }[] = [
    { value: 'off', label: 'Off' },
    { value: 'flag', label: 'Flag for review' },
    { value: 'cover', label: 'Block and flag' },
  ];

  const REFRESH_MS = 15_000;
  const LIVE_EVENTS = [...SEB_STAFF_EVENTS, 'seb_waiver', 'contest'] as const;

  let { id }: { id: string } = $props();

  let contest = $state.raw<AdminContest | null>(null);
  let data = $state.raw<ExamData | null>(null);
  let sebData = $state.raw<SEBOverview | null>(null);
  let examFlags = $state.raw<ExamFlag[]>([]);
  let flagsError = $state('');
  let loadError = $state('');

  const isOrganiser = $derived(organises(session.user?.role));
  const isAdmin = $derived(administers(session.user?.role));
  const base = $derived(`/api/admin/contests/${encodeURIComponent(id)}`);
  const page = loader(
    () => getJSON<AdminContest>(base),
    (c) => {
      contest = c;
      setTitle(routeTitle('contest-exam'), c.title);
    },
  );

  const loads = new RequestSequence();

  async function loadAll() {
    const req = loads.next();
    try {
      const d = await getJSON<ExamData>(`${base}/exam`);
      if (!page.live || !loads.isCurrent(req)) return;
      const wantFlags = d.exam_mode;
      const wantSEB = Boolean(d.seb_required ?? contest?.seb_required);
      const [flagsRes, sebRes] = await Promise.all([
        wantFlags
          ? getJSON<FlagsData>(`${base}/exam/flags`).then(
              (f) => ({ ok: true as const, value: f }),
              (e) => ({ ok: false as const, error: e }),
            )
          : Promise.resolve(null),
        wantSEB
          ? getJSON<SEBOverview>(`${base}/seb`).then(
              (s) => ({ ok: true as const, value: s }),
              (e) => ({ ok: false as const, error: e }),
            )
          : Promise.resolve(null),
      ]);
      if (!page.live || !loads.isCurrent(req)) return;
      if (sebRes !== null && !sebRes.ok) {
        if (!isSignedOut(sebRes.error)) loadError = errorText(sebRes.error);
        return;
      }
      data = d;
      loadError = '';
      if (flagsRes === null) {
        examFlags = [];
        flagsError = '';
      } else if (flagsRes.ok) {
        examFlags = flagsRes.value.flags ?? [];
        flagsError = '';
      } else if (!isSignedOut(flagsRes.error)) {
        flagsError = errorText(flagsRes.error);
      }
      sebData = sebRes === null ? null : sebRes.value;
    } catch (e) {
      if (!isSignedOut(e) && page.live && loads.isCurrent(req)) loadError = errorText(e);
    }
  }

  async function load() {
    await page.load();
    if (page.state === 'ready') await loadAll();
  }

  const maxFlags = $derived(data?.max_flags ?? 5);
  const currentPanelMode = $derived<PanelMode>(data?.panel_mode ?? contest?.panel_mode ?? 'flag');
  const sebRequired = $derived(Boolean(data?.seb_required ?? contest?.seb_required));
  const sebTurnedOff = $derived(Boolean(data?.seb_turned_off ?? sebData?.turned_off));

  const examFlagCountByUser = $derived.by(() => {
    const counts: Record<number, number> = {};
    for (const f of examFlags) counts[f.user_id] = (counts[f.user_id] ?? 0) + 1;
    return counts;
  });

  const unifiedFlags = $derived.by((): UnifiedFlag[] => {
    const examReviewer = (f: ExamFlag) => {
      if (f.state === 'pending') return 'None';
      if (f.auto) return 'Auto';
      if (f.reviewed_by === null) return 'Removed account';
      return f.reviewer_name || f.reviewer_email || 'Staff';
    };
    const out: UnifiedFlag[] = examFlags.map((f) => ({
      key: `exam-${f.id}`,
      source: 'exam',
      id: f.id,
      user_id: f.user_id,
      name: f.name,
      email: f.email,
      at: f.at,
      what: f.kind === 'side_panel' ? 'Side panel' : f.kind,
      detail: `${f.page_w} x ${f.page_h} on ${f.screen_w} x ${f.screen_h}`,
      state: f.state,
      auto: f.auto,
      reviewer: examReviewer(f),
      reason: f.reason || '',
      cap_reached: (examFlagCountByUser[f.user_id] ?? 0) >= maxFlags,
    }));
    for (const f of sebData?.flags ?? []) {
      out.push({
        key: `seb-${f.id}`,
        source: 'seb',
        id: f.id,
        user_id: f.user_id,
        name: f.name,
        email: f.email,
        at: f.created_at,
        what: sebFlagText(f.kind),
        detail: f.detail || '',
        state: f.state,
        auto: Boolean(f.auto),
        reviewer: f.state === 'pending' ? 'None' : f.auto ? 'Auto' : 'Staff',
        reason: f.reason || '',
      });
    }
    out.sort((a, b) => {
      const ap = a.state === 'pending' ? 0 : 1;
      const bp = b.state === 'pending' ? 0 : 1;
      return ap - bp || b.at - a.at;
    });
    return out;
  });

  const pendingByUser = $derived.by(() => {
    const counts: Record<number, number> = {};
    for (const f of unifiedFlags) {
      if (f.state === 'pending' && f.user_id !== null) {
        counts[f.user_id] = (counts[f.user_id] ?? 0) + 1;
      }
    }
    return counts;
  });

  const mergedStudents = $derived.by((): ExamStudentRow[] => {
    const byUser: Record<number, ExamStudentRow> = {};
    const defaultLimit = data?.limit ?? 0;
    for (const s of data?.students ?? []) {
      const derivedState = s.state ?? (s.ended ? 'ended_early' : 'in');
      byUser[s.user_id] = {
        user_id: s.user_id,
        name: s.name,
        email: s.email,
        state: derivedState,
        exits: s.exits,
        allowed: s.allowed,
        last_exit_at: s.last_exit_at,
        signs: s.signs,
        ended: s.ended,
        ended_at: s.ended_at,
        exempt: s.exempt,
        seb_browser_mode: Boolean(s.seb_browser_mode),
        run: null,
        pending_flags: pendingByUser[s.user_id] ?? 0,
      };
    }
    for (const run of sebData?.runs ?? []) {
      const existing = byUser[run.user_id];
      if (existing) {
        existing.run = run;
      } else {
        byUser[run.user_id] = {
          user_id: run.user_id,
          name: run.name,
          email: run.email,
          state: 'not_started',
          exits: 0,
          allowed: defaultLimit,
          last_exit_at: 0,
          signs: 0,
          ended: false,
          ended_at: 0,
          exempt: false,
          seb_browser_mode: false,
          run,
          pending_flags: pendingByUser[run.user_id] ?? 0,
        };
      }
    }
    for (const w of sebData?.waivers ?? []) {
      if (w.user_id === null) continue;
      const existing = byUser[w.user_id];
      if (existing) {
        existing.seb_browser_mode = true;
      } else {
        byUser[w.user_id] = {
          user_id: w.user_id,
          name: w.name || w.email,
          email: w.email,
          state: 'not_started',
          exits: 0,
          allowed: defaultLimit,
          last_exit_at: 0,
          signs: 0,
          ended: false,
          ended_at: 0,
          exempt: false,
          seb_browser_mode: true,
          run: null,
          pending_flags: pendingByUser[w.user_id] ?? 0,
        };
      }
    }
    return Object.values(byUser);
  });

  const panelModeLabel = (mode: PanelMode) => PANEL_MODES.find((m) => m.value === mode)?.label ?? mode;

  // Dialog state for one student, one flag, email lookup, or contest control.
  let acting = $state<{ action: DialogAction; student: ExamStudentRow | null; flag?: UnifiedFlag } | null>(null);
  let reason = $state('');
  let extra = $state('');
  let exits = $state('1');
  let nextPanelMode = $state<PanelMode>('flag');
  let editState = $state<'approved' | 'declined'>('approved');
  let lookupEmail = $state('');
  let error = $state('');
  let busy = $state(false);

  const WORDS: Record<DialogAction, string> = {
    'let-back': 'Let back in',
    allowance: 'Change exits allowed',
    'reset-exits': 'Reset exits',
    exempt: 'Exempt from full screen',
    unexempt: 'Remove exemption',
    'on-limit': '',
    'panel-mode': 'Change side panel check',
    'flag-approve': 'Approve flag',
    'flag-decline': 'Disagree with flag',
    'flag-edit': 'Edit review',
    'seb-turn-off': 'Turn off SEB for everyone',
    'seb-turn-on': 'Turn SEB back on',
    'seb-browser-mode': 'Switch to browser mode',
    'seb-require-again': 'Require SEB again',
    'seb-email-lookup': 'Browser mode',
  };

  const word = $derived(
    acting
      ? acting.action === 'on-limit'
        ? data?.on_limit === 'record'
          ? 'Switch to end the attempt'
          : 'Switch to record only'
        : acting.action === 'panel-mode'
          ? `Switch to ${panelModeLabel(nextPanelMode)}`
          : WORDS[acting.action]
      : '',
  );

  const dialogTitle = $derived.by(() => {
    if (!acting) return '';
    if (acting.action === 'seb-turn-off') return 'Turn off SEB for everyone';
    if (acting.action === 'seb-turn-on') return 'Turn Safe Exam Browser back on';
    if (acting.action === 'seb-email-lookup') return 'Switch a student to browser mode';
    if (acting.action === 'seb-browser-mode' && acting.student) return `Switch ${acting.student.name} to browser mode`;
    if (acting.action === 'seb-require-again' && acting.student) return `Require Safe Exam Browser for ${acting.student.name}`;
    if (acting.action === 'panel-mode') return 'Change side panel check';
    return acting.student ? `${word} ${acting.student.name}` : acting.flag ? `${word}: ${acting.flag.name}` : word;
  });

  function open(action: DialogAction, student: ExamStudentRow | null, opts?: { flag?: UnifiedFlag }) {
    acting = { action, student, flag: opts?.flag };
    reason = '';
    extra = '';
    exits = action === 'allowance' && student ? String(student.allowed) : '1';
    nextPanelMode = currentPanelMode;
    editState = opts?.flag?.state === 'approved' ? 'declined' : 'approved';
    lookupEmail = '';
    error = '';
  }

  const contestControls = $derived.by(() => {
    const items: { label: string; onselect: () => void; danger?: boolean }[] = [];
    if (sebRequired) {
      if (sebTurnedOff) {
        items.push({ label: 'Turn SEB back on', onselect: () => open('seb-turn-on', null) });
      } else {
        items.push({ label: 'Turn off SEB for everyone', danger: true, onselect: () => open('seb-turn-off', null) });
      }
      items.push({ label: 'Browser mode by email', onselect: () => open('seb-email-lookup', null) });
    }
    if (data?.exam_mode) {
      items.push({
        label: data.on_limit === 'record' ? 'Switch to end the attempt' : 'Switch to record only',
        onselect: () => open('on-limit', null),
      });
      items.push({
        label: `Side panel check: ${panelModeLabel(currentPanelMode)}`,
        onselect: () => open('panel-mode', null),
      });
    }
    return items;
  });

  const HELP: Record<DialogAction, string> = {
    'let-back': 'The attempt opens again and the exit count starts again. Staff read the reason; the student is not shown it.',
    allowance: 'Changes how many exits this student may use without resetting exits already used. Staff read the reason; the student is not shown it.',
    'reset-exits': 'The exit count starts again at the contest limit.',
    exempt: 'For a device that cannot go full screen, or an accommodation. The one window and dev tools rules still apply.',
    unexempt: 'The student has to stay in full screen again.',
    'on-limit': '',
    'panel-mode': '',
    'flag-approve': 'Marks this flag as suspicious. A flag is evidence for review, never an automatic verdict. Staff read the reason; the student is not shown it.',
    'flag-decline': 'Marks this flag as disagreed. Staff read the reason; the student is not shown it.',
    'flag-edit': 'Replaces the recorded review for this flag. Staff read the reason; the student is not shown it.',
    'seb-turn-off': '',
    'seb-turn-on': 'Students without browser mode will need Safe Exam Browser again. Turning it back on bumps the settings version.',
    'seb-browser-mode': '',
    'seb-require-again': '',
    'seb-email-lookup': 'Use this when a student has not started yet and needs to sit the exam in their normal browser.',
  };

  async function raiseReconnect(student: ExamStudentRow) {
    await sendJSON('POST', `${base}/seb/${student.user_id}/reconnects/raise`);
    showToast(`One more reconnect: ${student.name}`);
    await loadAll();
  }

  async function revealPassword(student: ExamStudentRow): Promise<{ password: string; visible_for_s: number }> {
    return sendJSON<{ password: string; visible_for_s: number }>('POST', `${base}/seb/${student.user_id}/run-password/reveal`);
  }

  async function confirmMasterCode() {
    const out = await sendJSON<{ confirmed_at: number; confirmed_by: string }>('POST', `${base}/seb/checklist`);
    if (sebData) {
      sebData = { ...sebData, master_confirmed_at: out.confirmed_at, master_confirmed_by: out.confirmed_by };
    }
    showToast('Master code confirmed');
    await loadAll();
  }

  function reviewFlag(flag: UnifiedFlag, mode: 'approve' | 'decline' | 'edit') {
    if (mode === 'approve') open('flag-approve', null, { flag });
    else if (mode === 'decline') open('flag-decline', null, { flag });
    else open('flag-edit', null, { flag });
  }

  async function submitLookup() {
    const email = lookupEmail.trim();
    if (!email) {
      error = 'Enter a student email address.';
      return;
    }
    busy = true;
    error = '';
    try {
      const res = await getJSON<{ account: { id: number; name: string; email: string } }>(
        `/api/admin/accounts?email=${encodeURIComponent(email)}`,
      );
      const a = res.account;
      const existing = mergedStudents.find((s) => s.user_id === a.id);
      const target: ExamStudentRow = existing ?? {
        user_id: a.id,
        name: a.name || a.email,
        email: a.email,
        state: 'not_started',
        exits: 0,
        allowed: data?.limit ?? 0,
        last_exit_at: 0,
        signs: 0,
        ended: false,
        ended_at: 0,
        exempt: false,
        seb_browser_mode: false,
        run: null as SEBRun | null,
        pending_flags: 0,
      };
      open(target.seb_browser_mode ? 'seb-require-again' : 'seb-browser-mode', target);
    } catch (e) {
      if (!isSignedOut(e)) error = errorText(e);
    } finally {
      busy = false;
    }
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!acting || busy) return;
    if (acting.action === 'seb-email-lookup') {
      await submitLookup();
      return;
    }
    const why = reason.trim();
    const isFlagOrPanel =
      acting.action === 'panel-mode' || acting.action === 'flag-approve' || acting.action === 'flag-decline' || acting.action === 'flag-edit';
    if (why.length < 10) {
      error = isFlagOrPanel ? 'Enter a reason of at least 10 characters before saving.' : 'Write a reason of 10 to 500 characters.';
      return;
    }
    if (why.length > 500) {
      error = 'Write a reason of 10 to 500 characters.';
      return;
    }
    const { action, student, flag } = acting;
    let method: 'POST' | 'PUT' = 'POST';
    let path = '';
    let body: Record<string, unknown> = { reason: why };
    if (action === 'on-limit') {
      method = 'PUT';
      path = '/exam/on-limit';
      body = { on_limit: data?.on_limit === 'record' ? 'end' : 'record', reason: why };
    } else if (action === 'panel-mode') {
      if (nextPanelMode === currentPanelMode) {
        error = 'Choose a different side panel check mode.';
        return;
      }
      method = 'PUT';
      path = '/exam/panel-mode';
      body = { panel_mode: nextPanelMode, reason: why };
    } else if (action === 'seb-turn-off' || action === 'seb-turn-on') {
      method = 'PUT';
      path = '/seb/turn-off';
      body = { off: action === 'seb-turn-off', reason: why };
    } else if ((action === 'seb-browser-mode' || action === 'seb-require-again') && student) {
      method = 'PUT';
      path = `/seb/${student.user_id}/browser-mode`;
      body = { browser_mode: action === 'seb-browser-mode', reason: why };
    } else if ((action === 'flag-approve' || action === 'flag-decline') && flag) {
      method = 'POST';
      path = flag.source === 'seb' ? `/seb/flags/${flag.id}/review` : `/exam/flags/${flag.id}/review`;
      body = { state: action === 'flag-approve' ? 'approved' : 'declined', reason: why };
    } else if (action === 'flag-edit' && flag) {
      method = 'PUT';
      path = `/exam/flags/${flag.id}/edit`;
      body = { state: editState, reason: why };
    } else if (student) {
      path = `/exam/${student.user_id}/${action === 'unexempt' ? 'exempt' : action}`;
      if (action === 'let-back') {
        const minutes = extra.trim() === '' ? 0 : Number(extra);
        if (!Number.isInteger(minutes) || minutes < 0 || minutes > 240) {
          error = 'Extra minutes is a whole number from 0 to 240.';
          return;
        }
        const rawExits = String(exits ?? '').trim();
        const allowed = Number(rawExits);
        if (rawExits === '' || !Number.isInteger(allowed) || allowed < 0 || allowed > 20) {
          error = 'Exits allowed must be a whole number from 0 to 20.';
          return;
        }
        body = { reason: why, extra_minutes: minutes, exits: allowed };
      } else if (action === 'allowance') {
        method = 'PUT';
        const minExits = student.exits;
        const rawExits = String(exits ?? '').trim();
        const allowed = Number(rawExits);
        if (rawExits === '' || !Number.isInteger(allowed) || allowed < minExits || allowed > 20) {
          error = `Exits allowed must be a whole number from ${minExits} to 20.`;
          return;
        }
        body = { exits: allowed, reason: why };
      } else if (action === 'exempt' || action === 'unexempt') {
        method = 'PUT';
        body = { exempt: action === 'exempt', reason: why };
      }
    }
    busy = true;
    error = '';
    try {
      await sendJSON<unknown>(method, `${base}${path}`, body);
      showToast(`${word}${student ? `: ${student.name}` : flag ? `: ${flag.name}` : ''}`);
      acting = null;
      await loadAll();
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return;
      if (e instanceof ApiError && e.status === 409 && e.code === 'already_reviewed') {
        error = 'This flag was already reviewed. Reload the page to see the current state.';
      } else if (e instanceof ApiError && e.status === 403 && action === 'flag-edit') {
        error = 'Only admins can edit a submitted review.';
      } else {
        error = errorText(e);
      }
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    setTitle(routeTitle('contest-exam'));
    if (!isOrganiser) page.forbid();
    else void load();

    const refresh = () => {
      if (page.state === 'ready' && !acting) void loadAll();
    };
    const stream = new LiveSubscription({
      events: [...LIVE_EVENTS],
      onEvent: (_type, d) => {
        if (sebEventForContest(d, id)) refresh();
      },
      onReconnect: refresh,
      poll: () => undefined,
    });
    stream.start();
    const timer = setInterval(refresh, REFRESH_MS);
    return () => {
      page.stop();
      stream.stop();
      clearInterval(timer);
    };
  });
</script>

{#if page.state === 'forbidden'}
  <PageHeader title="Exam" />
  <PageState kind="forbidden" message="Only organisers can see the exam page." />
{:else if page.state !== 'ready' || !contest}
  <PageHeader
    title={page.state === 'missing' ? 'Contest not found' : 'Exam'}
    crumbs={[{ label: 'Contests', href: '/admin/contests' }, { label: page.state === 'missing' ? 'Contest not found' : 'Exam' }]}
  />
  {#if page.state === 'loading'}
    <PageState kind="loading" message="Loading the contest" />
  {:else if page.state === 'missing'}
    <PageState kind="missing" message="There is no contest with that number." parent={{ href: '/admin/contests', label: 'Go back to the list.' }} />
  {:else}
    <PageState kind="error" message={page.error} onretry={load} />
  {/if}
{:else}
  <ContestAdminNav {id} slug={contest.slug} title={contest.title} state={contest.state} published={contest.published} exam={contest.exam_mode || contest.seb_required} current="exam" />

  {#if loadError && !data}
    <PageState kind="error" message={loadError} onretry={loadAll} />
  {:else if !data}
    <PageState kind="loading" message="Loading the exam attempts" />
  {:else if !data.exam_mode && !sebRequired}
    <p class="muted">Exam mode and Safe Exam Browser are off for this contest. Turn them on in Setup before the contest starts.</p>
  {:else}
    {#if loadError}
      <p class="field-error" role="alert">{loadError}</p>
    {/if}
    <SEBStaffPanel
      {id}
      contestTitle={contest.title}
      contestState={contest.state}
      startsAt={contest.starts_at}
      examMode={data.exam_mode}
      examLimit={data.limit}
      {sebRequired}
      {sebTurnedOff}
      keyUnverified={sebData?.key_unverified ?? 0}
      outsideSEB={sebData?.outside_seb ?? 0}
      masterConfirmedAt={sebData?.master_confirmed_at ?? null}
      masterConfirmedBy={sebData?.master_confirmed_by ?? ''}
      {isAdmin}
      students={mergedStudents}
      flags={unifiedFlags}
      {flagsError}
      {contestControls}
      onaction={(action, student) => open(action, student)}
      onraise={raiseReconnect}
      onreveal={revealPassword}
      onreviewflag={reviewFlag}
      onretryflags={loadAll}
      onconfirmmaster={confirmMasterCode}
    />
  {/if}

  <Dialog open={acting !== null} onclose={() => (acting = null)} {busy} title={dialogTitle} closeLabel="Close">
    {#if acting}
      <form class="form" novalidate onsubmit={submit}>
        {#if acting.action === 'seb-email-lookup'}
          <p class="field-help">{HELP['seb-email-lookup']}</p>
          <div class="field">
            <label for="seb-lookup-email">Student email</label>
            <input
              id="seb-lookup-email"
              class="input"
              type="email"
              autocomplete="off"
              placeholder="student@college.edu"
              bind:value={lookupEmail}
              aria-required="true"
            />
          </div>
        {:else}
          {#if acting.action === 'on-limit'}
            <p class="field-help">
              {data?.on_limit === 'record'
                ? 'Going over the limit then ends the attempt. Students already over the limit end at their next exit.'
                : 'Going over the limit is then only recorded. Nobody is ended, and the page keeps the count.'}
            </p>
          {:else if acting.action === 'panel-mode'}
            <fieldset class="group">
              <legend>Side panel check</legend>
              {#each PANEL_MODES as opt (opt.value)}
                <label class="choice">
                  <input type="radio" name="exam-panel-mode" value={opt.value} bind:group={nextPanelMode} />
                  {opt.label}
                </label>
              {/each}
            </fieldset>
            <p class="field-help">
              {nextPanelMode === 'off'
                ? 'Students will not be flagged or covered for a side panel. Any active side panel cover drops within a few seconds.'
                : nextPanelMode === 'cover'
                  ? 'A side panel open in full screen hides the statement, shows a cover and records a flag for review.'
                  : 'A side panel open in full screen records a flag for review without covering the page.'}
            </p>
          {:else if acting.action === 'seb-turn-off'}
            <p class="field-help">
              {mergedStudents.length === 0
                ? 'Every student can sit the exam in their normal browser from now on. Their saved code stays. This is recorded with your name.'
                : `Every student (${mergedStudents.length} on this list) can sit the exam in their normal browser from now on. Their saved code stays. This is recorded with your name.`}
            </p>
          {:else if acting.action === 'seb-browser-mode' && acting.student}
            <p class="field-help">{acting.student.name} sits the exam in their normal browser. Safe Exam Browser checks stop for them. This is recorded with your name.</p>
          {:else if acting.action === 'seb-require-again' && acting.student}
            <p class="field-help">{acting.student.name} will need Safe Exam Browser for the exam again. This is recorded with your name.</p>
          {:else}
            <p class="field-help">{HELP[acting.action]}</p>
          {/if}
          {#if acting.action === 'flag-edit'}
            <fieldset class="group">
              <legend>Decision</legend>
              <label class="choice">
                <input type="radio" name="flag-edit-state" value="approved" bind:group={editState} />
                Approve flag
              </label>
              <label class="choice">
                <input type="radio" name="flag-edit-state" value="declined" bind:group={editState} />
                Disagree with flag
              </label>
            </fieldset>
          {/if}
          <div class="field">
            <label for="exam-reason">Reason</label>
            <textarea id="exam-reason" class="input" rows="3" aria-required="true" bind:value={reason}></textarea>
            <p class="field-help">10 to 500 characters. Staff read this. The student is not shown it.</p>
          </div>
          {#if acting.action === 'let-back'}
            <div class="field">
              <label for="exam-exits">Exits allowed</label>
              <input id="exam-exits" class="input" type="number" min="0" max="20" step="1" bind:value={exits} />
              <p class="field-help">From 0 to 20. Exits used start again at 0.</p>
            </div>
            <div class="field">
              <label for="exam-extra">Extra minutes (optional)</label>
              <input id="exam-extra" class="input" inputmode="numeric" bind:value={extra} />
              <p class="field-help">Added to this student's time only, up to 240.</p>
            </div>
          {:else if acting.action === 'allowance' && acting.student}
            <div class="field">
              <label for="exam-exits">Exits allowed</label>
              <input id="exam-exits" class="input" type="number" min={acting.student.exits} max="20" step="1" bind:value={exits} />
              <p class="field-help">At least {acting.student.exits}, the exits this student has already used, and at most 20. Exits already used still count.</p>
            </div>
          {/if}
        {/if}
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
        <div class="actions">
          <button type="submit" class="btn {acting.action === 'seb-turn-off' ? 'btn-danger' : 'btn-primary'}" disabled={busy}>
            {acting.action === 'seb-email-lookup' ? 'Continue' : word}
          </button>
          <button type="button" class="btn btn-quiet" disabled={busy} onclick={() => (acting = null)}>Cancel</button>
        </div>
      </form>
    {/if}
  </Dialog>
{/if}

<style>
  .group {
    border: 0;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--space-2);
  }

  .group legend {
    font-weight: 500;
    margin-bottom: var(--space-1);
  }

  .choice {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  .form {
    display: grid;
    gap: var(--space-4);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }
</style>
