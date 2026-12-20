<!--
  ContestExam: the organiser's Exam and Safe Exam Browser page for one contest,
  at /admin/contests/{id}/exam (lazy, staff only, linked from the Exam tab).
  Shows Safe Exam Browser escape hatches (Turn off SEB for everyone and
  per-student browser mode with reason dialogs) when SEB is required, and one
  table row per student who started when exam mode is on. Every action asks
  for a reason of 10 to 500 characters that staff read. The list refreshes on
  a timer, because exits and waivers change live.

  Props: `id`, the contest number from the route.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import Badge from '../components/Badge.svelte';
  import ContestAdminNav from '../components/ContestAdminNav.svelte';
  import Dialog from '../components/Dialog.svelte';
  import MonoDigits from '../components/MonoDigits.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PageState from '../components/PageState.svelte';
  import SEBStaffPanel from '../components/SEBStaffPanel.svelte';
  import { ApiError, errorText, getJSON, isSignedOut, sendJSON } from '../lib/api';
  import type { AdminContest, ExamFlag, FlagPolicy, PanelMode } from '../lib/contests';
  import { formatDateTime } from '../lib/format';
  import { setTitle } from '../lib/head';
  import { loader } from '../lib/loader.svelte';
  import { administers, organises } from '../lib/roles';
  import { routeTitle } from '../lib/routing';
  import { session } from '../lib/session.svelte';
  import { ticker, useTicker } from '../lib/ticker.svelte';
  import { showToast } from '../lib/toast.svelte';

  interface Student {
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
    students: Student[];
  }
  interface FlagsData {
    flags: ExamFlag[];
    total: number;
  }
  type Action =
    | 'let-back'
    | 'allowance'
    | 'reset-exits'
    | 'exempt'
    | 'unexempt'
    | 'on-limit'
    | 'panel-mode'
    | 'flag-approve'
    | 'flag-decline'
    | 'flag-edit'
    | 'seb-turn-off'
    | 'seb-turn-on'
    | 'seb-browser-mode'
    | 'seb-require-again';

  const PANEL_MODES: readonly { value: PanelMode; label: string }[] = [
    { value: 'off', label: 'Off' },
    { value: 'flag', label: 'Flag for review' },
    { value: 'cover', label: 'Block and flag' },
  ];

  const RECENT_MS = 5 * 60_000;
  const REFRESH_MS = 15_000;

  let { id }: { id: string } = $props();

  let contest = $state.raw<AdminContest | null>(null);
  let data = $state.raw<ExamData | null>(null);
  let flags = $state.raw<ExamFlag[]>([]);
  let flagsError = $state('');
  let loadError = $state('');
  let attentionOnly = $state(false);
  let lookupEmail = $state('');
  let sebReload = $state(0);
  let lookupError = $state('');
  let lookupBusy = $state(false);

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

  async function loadExam() {
    try {
      const d = await getJSON<ExamData>(`${base}/exam`);
      if (!page.live) return;
      data = d;
      loadError = '';
      if (d.exam_mode) {
        try {
          const f = await getJSON<FlagsData>(`${base}/exam/flags`);
          if (!page.live) return;
          flags = f.flags ?? [];
          flagsError = '';
        } catch (e) {
          if (!isSignedOut(e) && page.live) flagsError = errorText(e);
        }
      } else {
        flags = [];
        flagsError = '';
      }
    } catch (e) {
      if (!isSignedOut(e) && page.live) loadError = errorText(e);
    }
  }

  async function load() {
    await page.load();
    if (page.state === 'ready') await loadExam();
  }

  const pendingUsers = $derived(new Set(flags.filter((f) => f.state === 'pending').map((f) => f.user_id)));
  const flagCountByUser = $derived.by(() => {
    const counts: Record<number, number> = {};
    for (const f of flags) counts[f.user_id] = (counts[f.user_id] ?? 0) + 1;
    return counts;
  });
  const maxFlags = $derived(data?.max_flags ?? 5);
  const currentPanelMode = $derived<PanelMode>(data?.panel_mode ?? contest?.panel_mode ?? 'flag');
  const sebRequired = $derived(Boolean(data?.seb_required ?? contest?.seb_required));
  const browserModeCount = $derived((data?.students ?? []).filter((s) => s.seb_browser_mode).length);

  const needsAttention = (s: Student, now: number) =>
    s.ended || s.signs > 0 || pendingUsers.has(s.user_id) || (s.last_exit_at > 0 && now - s.last_exit_at <= RECENT_MS);
  const shown = $derived((data?.students ?? []).filter((s) => !attentionOnly || needsAttention(s, ticker.now)));
  const stateWord = (s: Student) => {
    if (s.state === 'banned') return 'Banned';
    if (s.state === 'finished') return 'Finished';
    if (s.state === 'not_started') return 'Not started';
    if (s.state === 'ended_early' || s.ended) return 'Ended early';
    return s.exempt ? 'Exempt' : 'In the exam';
  };
  const signsText = (n: number) => (n === 0 ? 'None' : n === 1 ? '1 sign' : `${n} signs`);
  const flagEventText = (kind: string) => (kind === 'side_panel' ? 'Side panel' : kind);
  const flagStateText = (state: ExamFlag['state']) => (state === 'approved' ? 'Approved (suspicious)' : state === 'declined' ? 'Disagreed' : 'Pending');
  const flagStateTone = (state: ExamFlag['state']) => (state === 'approved' ? 'bad' : state === 'declined' ? 'neutral' : 'wait');
  const flagReviewerText = (f: ExamFlag) => {
    if (f.state === 'pending') return 'None';
    if (f.auto) return 'Auto';
    if (f.reviewed_by === null) return 'Removed account';
    return f.reviewer_name || f.reviewer_email || 'Staff';
  };
  const panelModeLabel = (mode: PanelMode) => PANEL_MODES.find((m) => m.value === mode)?.label ?? mode;

  // The dialog for the action on one student, one flag, or on the contest.
  let acting = $state<{ action: Action; student: Student | null; flag?: ExamFlag; nextPanelMode?: PanelMode } | null>(null);
  let reason = $state('');
  let extra = $state('');
  let exits = $state('1');
  let editState = $state<'approved' | 'declined'>('approved');
  let error = $state('');
  let busy = $state(false);

  const WORDS: Record<Action, string> = {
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
    'seb-turn-off': 'Turn off SEB',
    'seb-turn-on': 'Turn SEB back on',
    'seb-browser-mode': 'Switch to browser mode',
    'seb-require-again': 'Require SEB again',
  };
  const word = $derived(
    acting
      ? acting.action === 'on-limit'
        ? data?.on_limit === 'record'
          ? 'Switch to end the attempt'
          : 'Switch to record only'
        : acting.action === 'panel-mode' && acting.nextPanelMode
          ? `Switch to ${panelModeLabel(acting.nextPanelMode)}`
          : WORDS[acting.action]
      : '',
  );
  const dialogTitle = $derived.by(() => {
    if (!acting) return '';
    if (acting.action === 'seb-turn-off') return 'Turn off SEB for everyone';
    if (acting.action === 'seb-turn-on') return 'Turn Safe Exam Browser back on';
    if (acting.action === 'seb-browser-mode' && acting.student) return `Switch ${acting.student.name} to browser mode`;
    if (acting.action === 'seb-require-again' && acting.student) return `Require Safe Exam Browser for ${acting.student.name}`;
    return acting.student ? `${word} ${acting.student.name}` : acting.flag ? `${word}: ${acting.flag.name}` : word;
  });

  function open(action: Action, student: Student | null, opts?: { flag?: ExamFlag; nextPanelMode?: PanelMode }) {
    acting = { action, student, flag: opts?.flag, nextPanelMode: opts?.nextPanelMode };
    reason = '';
    extra = '';
    exits = action === 'allowance' && student ? String(student.allowed) : '1';
    editState = opts?.flag?.state === 'approved' ? 'declined' : 'approved';
    error = '';
  }

  /** The student row for an account, or a not-started row for someone not in the list yet. */
  function studentFor(a: { user_id: number; name: string; email: string }): Student {
    return (data?.students ?? []).find((s) => s.user_id === a.user_id) ?? {
      ...a,
      state: 'not_started',
      exits: 0,
      allowed: data?.limit ?? 0,
      last_exit_at: 0,
      signs: 0,
      ended: false,
      ended_at: 0,
      exempt: false,
      seb_browser_mode: false,
    };
  }

  async function lookupForBrowserMode(event: SubmitEvent) {
    event.preventDefault();
    const email = lookupEmail.trim();
    if (!email || lookupBusy) return;
    lookupBusy = true;
    lookupError = '';
    try {
      const res = await getJSON<{ account: { id: number; name: string; email: string } }>(
        `/api/admin/accounts?email=${encodeURIComponent(email)}`,
      );
      const a = res.account;
      const target = studentFor({ user_id: a.id, name: a.name || a.email, email: a.email });
      lookupEmail = '';
      open(target.seb_browser_mode ? 'seb-require-again' : 'seb-browser-mode', target);
    } catch (e) {
      if (!isSignedOut(e)) lookupError = errorText(e);
    } finally {
      lookupBusy = false;
    }
  }

  const HELP: Record<Action, string> = {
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
    'seb-turn-off': 'Every student can sit the exam in their normal browser from now on. Their saved code stays. This is recorded with your name.',
    'seb-turn-on': 'Students without browser mode will need Safe Exam Browser again. Turning it back on bumps the settings version.',
    'seb-browser-mode': '',
    'seb-require-again': '',
  };

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!acting || busy) return;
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
    const { action, student, flag, nextPanelMode } = acting;
    let method: 'POST' | 'PUT' = 'POST';
    let path = '';
    let body: Record<string, unknown> = { reason: why };
    if (action === 'on-limit') {
      method = 'PUT';
      path = '/exam/on-limit';
      body = { on_limit: data?.on_limit === 'record' ? 'end' : 'record', reason: why };
    } else if (action === 'panel-mode' && nextPanelMode) {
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
      path = `/exam/flags/${flag.id}/review`;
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
      sebReload++;
      await loadExam();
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
    const stop = useTicker();
    const timer = setInterval(() => {
      if (page.state === 'ready' && !acting) void loadExam();
    }, REFRESH_MS);
    return () => {
      page.stop();
      stop();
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

  {#if loadError}
    <PageState kind="error" message={loadError} onretry={loadExam} />
  {:else if !data}
    <PageState kind="loading" message="Loading the exam attempts" />
  {:else if !data.exam_mode && !sebRequired}
    <p class="muted">Exam mode and Safe Exam Browser are off for this contest. Turn them on in Setup before the contest starts.</p>
  {:else}
    {#if sebRequired}
      <section class="seb-section" aria-labelledby="seb-heading">
        <div class="seb-head">
          <div class="seb-summary">
            <h2 id="seb-heading">Safe Exam Browser</h2>
            {#if data.seb_turned_off}
              <div class="banner banner-info" role="status">
                <p><strong>Safe Exam Browser is turned off for everyone.</strong> Every student can sit this contest in their normal browser.</p>
              </div>
            {:else}
              <p class="muted">
                Safe Exam Browser is required. {browserModeCount === 0 ? 'No students' : browserModeCount === 1 ? '1 student' : `${browserModeCount} students`} in browser mode.
              </p>
            {/if}
          </div>
          {#if data.seb_turned_off}
            <button type="button" class="btn btn-secondary btn-compact" onclick={() => open('seb-turn-on', null)}>Turn SEB back on</button>
          {:else}
            <button type="button" class="btn btn-danger-secondary btn-compact" onclick={() => open('seb-turn-off', null)}>Turn off SEB for everyone</button>
          {/if}
        </div>

        <form class="seb-lookup" novalidate onsubmit={lookupForBrowserMode}>
          <div class="field seb-lookup-field">
            <label for="seb-lookup-email">Switch a student to browser mode by email</label>
            <input
              id="seb-lookup-email"
              class="input"
              type="email"
              autocomplete="off"
              placeholder="student@college.edu"
              bind:value={lookupEmail}
              aria-invalid={lookupError ? 'true' : undefined}
              aria-describedby={lookupError ? 'seb-lookup-error' : undefined}
            />
          </div>
          <button type="submit" class="btn btn-secondary btn-compact" disabled={lookupBusy || lookupEmail.trim() === ''}>Browser mode</button>
        </form>
        {#if lookupError}<p id="seb-lookup-error" class="field-error" role="alert">{lookupError}</p>{/if}

        <SEBStaffPanel {id} browserMode={browserModeCount} reload={sebReload} onbrowsermode={(s) => open('seb-browser-mode', studentFor(s))} />

        {#if !data.exam_mode}
          {#if data.students.length === 0}
            <p class="muted">No student has started or been switched to browser mode yet.</p>
          {:else}
            <div class="table-wrap">
              <table class="table table-stack">
                <caption class="visually-hidden">Safe Exam Browser status for students in {contest.title}</caption>
                <thead>
                  <tr>
                    <th scope="col">Student</th>
                    <th scope="col">SEB access</th>
                    <th scope="col"><span class="visually-hidden">Actions</span></th>
                  </tr>
                </thead>
                <tbody>
                  {#each data.students as s (s.user_id)}
                    <tr>
                      <th scope="row">{s.name}<span class="muted small email">{s.email}</span></th>
                      <td>
                        <span class="lbl">SEB access </span>
                        {#if s.seb_browser_mode}
                          <Badge text="Browser mode" />
                        {:else if data.seb_turned_off}
                          <Badge text="Turned off for everyone" />
                        {:else}
                          <Badge tone="ok" text="SEB required" />
                        {/if}
                      </td>
                      <td>
                        <div class="acts">
                          {#if s.seb_browser_mode}
                            <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('seb-require-again', s)}>Require SEB again<span class="visually-hidden"> for {s.name}</span></button>
                          {:else}
                            <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('seb-browser-mode', s)}>Browser mode<span class="visually-hidden"> for {s.name}</span></button>
                          {/if}
                        </div>
                      </td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            </div>
          {/if}
        {/if}
      </section>
    {/if}

    {#if data.exam_mode}
    <div class="bar">
      <p class="lead">
        Students may leave full screen {data.limit === 1 ? 'once' : `${data.limit} times`}.
        {data.on_limit === 'record' ? 'Going over is recorded and nothing ends.' : 'Going over ends the attempt.'}
        Signs are signs, not proof.
      </p>
      <div class="tools">
        <label class="check"><input type="checkbox" bind:checked={attentionOnly} /> Needs attention</label>
        <button type="button" class="btn btn-secondary btn-compact" onclick={() => open('on-limit', null)}>
          {data.on_limit === 'record' ? 'Switch to end the attempt' : 'Switch to record only'}
        </button>
        <div class="panel-group" role="group" aria-labelledby="exam-panel-mode-label">
          <span id="exam-panel-mode-label" class="panel-label">Side panel check</span>
          <div class="panel-choices">
            {#each PANEL_MODES as opt (opt.value)}
              <button
                type="button"
                class="btn btn-secondary btn-compact panel-btn"
                aria-pressed={currentPanelMode === opt.value}
                onclick={() => {
                  if (currentPanelMode !== opt.value) open('panel-mode', null, { nextPanelMode: opt.value });
                }}
              >
                {opt.label}
              </button>
            {/each}
          </div>
        </div>
      </div>
    </div>

    {#if data.students.length === 0}
      <p class="muted">No student has started yet.</p>
    {:else if shown.length === 0}
      <p class="muted">No student needs attention.</p>
    {:else}
      <div class="table-wrap">
        <table class="table table-stack">
          <caption class="visually-hidden">Exam attempts in {contest.title}</caption>
          <thead>
            <tr>
              <th scope="col">Student</th>
              <th scope="col">State</th>
              <th scope="col" class="num">Exits</th>
              <th scope="col">Last exit</th>
              <th scope="col">Signs</th>
              <th scope="col">Ended</th>
              <th scope="col"><span class="visually-hidden">Actions</span></th>
            </tr>
          </thead>
          <tbody>
            {#each shown as s (s.user_id)}
              <tr>
                <th scope="row">{s.name}<span class="muted small email">{s.email}</span></th>
                <td>
                  {stateWord(s)}
                  {#if sebRequired && s.seb_browser_mode}
                    <Badge text="Browser mode" />
                  {/if}
                </td>
                <td class="num"><span class="lbl">Exits </span><MonoDigits text={`${s.exits} of ${s.allowed}`} /></td>
                <td><span class="lbl">Last exit </span>{#if s.last_exit_at}<MonoDigits text={formatDateTime(s.last_exit_at)} />{:else}None{/if}</td>
                <td><span class="lbl">Signs </span>{signsText(s.signs)}</td>
                <td><span class="lbl">Ended </span>{#if s.ended_at}<MonoDigits text={formatDateTime(s.ended_at)} />{:else}Not ended{/if}</td>
                <td>
                  <div class="acts">
                  {#if s.state !== 'not_started'}
                    {#if s.ended}
                      <button type="button" class="btn btn-secondary btn-compact" onclick={() => open('let-back', s)}>Let back in<span class="visually-hidden"> {s.name}</span></button>
                    {/if}
                    {#if !s.ended && !s.exempt}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('allowance', s)}>Change exits allowed<span class="visually-hidden"> for {s.name}</span></button>
                    {/if}
                    {#if !s.ended && (s.exits > 0 || s.allowed !== data.limit)}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('reset-exits', s)}>Reset exits<span class="visually-hidden"> for {s.name}</span></button>
                    {/if}
                    {#if s.exempt}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('unexempt', s)}>Remove exemption<span class="visually-hidden"> for {s.name}</span></button>
                    {:else}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('exempt', s)}>Exempt from full screen<span class="visually-hidden"> for {s.name}</span></button>
                    {/if}
                  {/if}
                  {#if sebRequired}
                    {#if s.seb_browser_mode}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('seb-require-again', s)}>Require SEB again<span class="visually-hidden"> for {s.name}</span></button>
                    {:else}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('seb-browser-mode', s)}>Browser mode<span class="visually-hidden"> for {s.name}</span></button>
                    {/if}
                  {/if}
                  </div>
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}

    <section class="flags-section" aria-labelledby="exam-flags-heading">
      <h2 id="exam-flags-heading">Suspicious flags</h2>
      <p class="muted small flags-help">Auto: set by the contest's incoming flags rule, not by a person.</p>
      {#if flagsError}
        <PageState kind="error" message={flagsError} onretry={loadExam} />
      {:else if flags.length === 0}
        <p class="muted">No suspicious flags recorded.</p>
      {:else}
        <div class="table-wrap">
          <table class="table table-stack">
            <caption class="visually-hidden">Suspicious flags in {contest.title}</caption>
            <thead>
              <tr>
                <th scope="col">Student</th>
                <th scope="col">Time</th>
                <th scope="col">Event</th>
                <th scope="col">Dimensions</th>
                <th scope="col">State</th>
                <th scope="col">Reviewer</th>
                <th scope="col">Reason</th>
                <th scope="col"><span class="visually-hidden">Actions</span></th>
              </tr>
            </thead>
            <tbody>
              {#each flags as f (f.id)}
                <tr>
                  <th scope="row">
                    {f.name}
                    <span class="muted small email">{f.email}</span>
                    {#if (flagCountByUser[f.user_id] ?? 0) >= maxFlags}
                      <span class="muted small cap-note">Cap reached: later flags were not stored</span>
                    {/if}
                  </th>
                  <td><span class="lbl">Time </span><MonoDigits text={formatDateTime(f.at)} /></td>
                  <td><span class="lbl">Event </span>{flagEventText(f.kind)}</td>
                  <td><span class="lbl">Dimensions </span><MonoDigits text={`${f.page_w} x ${f.page_h} on ${f.screen_w} x ${f.screen_h}`} /></td>
                  <td>
                    <span class="lbl">State </span>
                    <span class="state-badges">
                      <Badge tone={flagStateTone(f.state)} text={flagStateText(f.state)} />
                      {#if f.auto}
                        <Badge tone="muted" text="Auto" />
                      {/if}
                    </span>
                  </td>
                  <td><span class="lbl">Reviewer </span>{flagReviewerText(f)}</td>
                  <td><span class="lbl">Reason </span>{f.reason || 'None'}</td>
                  <td>
                    <div class="acts">
                    {#if f.state === 'pending'}
                      <button type="button" class="btn btn-secondary btn-compact" onclick={() => open('flag-approve', null, { flag: f })}>
                        Approve flag<span class="visually-hidden"> for {f.name}</span>
                      </button>
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('flag-decline', null, { flag: f })}>
                        Disagree with flag<span class="visually-hidden"> for {f.name}</span>
                      </button>
                    {:else if isAdmin}
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => open('flag-edit', null, { flag: f })}>
                        Edit review<span class="visually-hidden"> for {f.name}</span>
                      </button>
                    {/if}
                    </div>
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>
    {/if}
  {/if}

  <Dialog open={acting !== null} onclose={() => (acting = null)} {busy} title={dialogTitle} closeLabel="Close">
    {#if acting}
      <form class="form" novalidate onsubmit={submit}>
        {#if acting.action === 'on-limit'}
          <p class="field-help">
            {data?.on_limit === 'record'
              ? 'Going over the limit then ends the attempt. Students already over the limit end at their next exit.'
              : 'Going over the limit is then only recorded. Nobody is ended, and the page keeps the count.'}
          </p>
        {:else if acting.action === 'panel-mode' && acting.nextPanelMode}
          <p class="field-help">
            {acting.nextPanelMode === 'off'
              ? 'Students will not be flagged or covered for a side panel. Any active side panel cover drops within a few seconds.'
              : acting.nextPanelMode === 'cover'
                ? 'A side panel open in full screen hides the statement, shows a cover and records a suspicious flag for review.'
                : 'A side panel open in full screen records a suspicious flag for review without covering the page.'}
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
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
        <div class="actions">
          <button type="submit" class="btn {acting.action === 'seb-turn-off' ? 'btn-danger' : 'btn-primary'}" disabled={busy}>{word}</button>
          <button type="button" class="btn btn-quiet" disabled={busy} onclick={() => (acting = null)}>Cancel</button>
        </div>
      </form>
    {/if}
  </Dialog>
{/if}

<style>
  .bar {
    display: grid;
    gap: var(--space-3);
    margin: var(--space-5) 0 var(--space-4);
    justify-items: start;
  }

  .seb-section {
    display: grid;
    gap: var(--space-4);
    margin-top: var(--space-5);
    padding-bottom: var(--space-5);
    border-bottom: var(--rule) solid var(--line);
  }

  .seb-head {
    display: flex;
    flex-wrap: wrap;
    align-items: start;
    justify-content: space-between;
    gap: var(--space-4);
  }

  .seb-summary {
    display: grid;
    gap: var(--space-2);
    max-width: var(--measure-wide);
  }

  .seb-lookup {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-3);
  }

  .seb-lookup-field {
    flex: 1 1 18rem;
    max-width: var(--measure-narrow);
  }

  .lead {
    max-width: var(--measure-wide);
  }

  .tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-4);
  }

  .check {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
  }

  .panel-group {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .panel-label {
    font-size: var(--fs-0);
    color: var(--ink-muted);
  }

  .panel-choices {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1);
  }

  .panel-btn[aria-pressed='true'] {
    border-color: var(--act);
    background: var(--act-tint);
    color: var(--act);
  }

  .flags-section {
    margin-top: var(--space-7);
    display: grid;
    gap: var(--space-3);
  }

  .flags-help {
    margin: 0;
  }

  .cap-note {
    display: block;
    font-weight: normal;
  }

  .state-badges {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }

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

  .email {
    display: block;
    font-weight: normal;
  }

  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .lbl {
    display: none;
    color: var(--ink-muted);
  }

  @media (width < 768px) {
    .lbl {
      display: inline;
    }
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
