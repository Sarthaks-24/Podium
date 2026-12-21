<!--
  SEBStaffPanel: the unified staff exam dashboard view (v3.0.0 stage H4,
  V300-93). Renders in order: state line with Organiser sheet button and
  Contest controls menu; a needs-attention strip (top 5 rows, polite live
  count); one Students table with filter chips, search, status, reconnects
  left, exits, pending flags, run password reveal (60 s countdown, hide button,
  logged server side), one primary action by state and a More menu; and one
  merged Flags table with the footer note. Holds no reload timers: the parent
  ContestExam owns the single live stream and fallback timer.

  Props: contest metadata, unified `students` and `flags`, `contestControls`,
  and callbacks for row actions, reconnect grant, run password reveal, and
  flag review.
-->
<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Badge from './Badge.svelte';
  import ExamRowMenu, { type RowMenuItem } from './ExamRowMenu.svelte';
  import MonoDigits from './MonoDigits.svelte';
  import PageState from './PageState.svelte';
  import { errorText } from '../lib/api';
  import { formatDateTime, formatDayTime } from '../lib/format';
  import {
    compareExamStudents,
    examStateLine,
    inExamCount,
    plainFlagDetail,
    studentAttention,
    studentStatus,
    type ExamStudentRow,
    type StudentAttention,
    type UnifiedFlag,
  } from '../lib/seb';
  import { refreshTicker, ticker, useTicker } from '../lib/ticker.svelte';

  export type StudentAction =
    | 'let-back'
    | 'allowance'
    | 'reset-exits'
    | 'exempt'
    | 'unexempt'
    | 'seb-browser-mode'
    | 'seb-require-again';

  type FilterId = 'all' | 'attention' | 'in-seb' | 'browser' | 'not-started';

  interface ContestControl {
    label: string;
    onselect: () => void;
    danger?: boolean;
  }

  interface Props {
    id: string;
    contestTitle: string;
    contestState?: string;
    startsAt?: number | null;
    examMode: boolean;
    examLimit: number;
    sebRequired: boolean;
    sebTurnedOff: boolean;
    keyUnverified: number;
    outsideSEB: number;
    masterConfirmedAt?: number | null;
    masterConfirmedBy?: string;
    isAdmin: boolean;
    students: ExamStudentRow[];
    flags: UnifiedFlag[];
    flagsError: string;
    contestControls: ContestControl[];
    onaction: (action: StudentAction, student: ExamStudentRow) => void;
    onraise: (student: ExamStudentRow) => Promise<void>;
    onreveal: (student: ExamStudentRow) => Promise<{ password: string; visible_for_s: number }>;
    onreviewflag: (flag: UnifiedFlag, mode: 'approve' | 'decline' | 'edit') => void;
    onretryflags: () => void;
    onconfirmmaster?: () => Promise<void>;
  }

  let {
    id,
    contestTitle,
    contestState = 'live',
    startsAt = null,
    examMode,
    examLimit,
    sebRequired,
    sebTurnedOff,
    keyUnverified,
    outsideSEB,
    masterConfirmedAt = null,
    masterConfirmedBy = '',
    isAdmin,
    students,
    flags,
    flagsError,
    contestControls,
    onaction,
    onraise,
    onreveal,
    onreviewflag,
    onretryflags,
    onconfirmmaster,
  }: Props = $props();

  let filter = $state<FilterId>('all');
  let search = $state('');
  let revealed = $state<Record<number, { password: string; expiresAt: number; visibleForS: number }>>({});
  let actionError = $state('');
  let announce = $state('');
  let busyUsers = $state<Record<number, boolean>>({});
  let confirmingMaster = $state(false);
  let destroyed = false;
  const hideTimers: Record<number, ReturnType<typeof setTimeout>> = {};

  function setBusy(userId: number, on: boolean) {
    const next = { ...busyUsers };
    if (on) next[userId] = true;
    else delete next[userId];
    busyUsers = next;
  }

  function clearAllHideTimers() {
    for (const k of Object.keys(hideTimers)) {
      const idNum = Number(k);
      clearTimeout(hideTimers[idNum]);
      delete hideTimers[idNum];
    }
  }

  onMount(() => {
    const stop = useTicker();
    return () => {
      destroyed = true;
      stop();
      clearAllHideTimers();
    };
  });

  // Reset revealed secrets and filters when switching contests.
  $effect(() => {
    void id;
    revealed = {};
    announce = '';
    actionError = '';
    filter = 'all';
    search = '';
    clearAllHideTimers();
  });

  const now = $derived(ticker.now);
  const isUpcoming = $derived(contestState === 'upcoming' && (startsAt === null || now < startsAt));

  const enriched = $derived.by(() => {
    const sorted = [...students].sort((a, b) => compareExamStudents(a, b, now, sebRequired, sebTurnedOff, formatDayTime));
    return sorted.map((s) => ({
      s,
      status: studentStatus(s, now, sebRequired, sebTurnedOff),
      att: studentAttention(s, now, sebRequired, sebTurnedOff, formatDayTime),
    }));
  });

  const attentionRows = $derived(enriched.filter((r) => r.att.needs));
  const attentionCountText = $derived(
    `${attentionRows.length} ${attentionRows.length === 1 ? 'student needs' : 'students need'} attention`,
  );
  const pendingFlagCount = $derived(flags.filter((f) => f.state === 'pending').length);
  const inExam = $derived(inExamCount(students));
  const stateLine = $derived(examStateLine(inExam, attentionRows.length, pendingFlagCount));

  const filterChips = $derived<{ id: FilterId; label: string }[]>(
    sebRequired
      ? [
          { id: 'all', label: 'All' },
          { id: 'attention', label: 'Needs attention' },
          { id: 'in-seb', label: 'In SEB' },
          { id: 'browser', label: 'Browser mode' },
          { id: 'not-started', label: 'Not started' },
        ]
      : [
          { id: 'all', label: 'All' },
          { id: 'attention', label: 'Needs attention' },
          { id: 'not-started', label: 'Not started' },
        ],
  );

  function matchesFilter(r: (typeof enriched)[number]): boolean {
    switch (filter) {
      case 'attention':
        return r.att.needs;
      case 'in-seb':
        return !r.s.seb_browser_mode && r.s.run !== null && r.s.run.used_at !== null && r.s.run.ended_at === null && !r.s.ended && r.s.state !== 'finished' && r.s.state !== 'banned';
      case 'browser':
        return r.s.seb_browser_mode;
      case 'not-started':
        return r.s.state === 'not_started' && (r.s.run === null || r.s.run.used_at === null);
      default:
        return true;
    }
  }

  const filtered = $derived.by(() => {
    const q = search.trim().toLowerCase();
    return enriched.filter((r) => {
      if (!matchesFilter(r)) return false;
      if (q === '') return true;
      return r.s.name.toLowerCase().includes(q) || r.s.email.toLowerCase().includes(q);
    });
  });

  function hideSecret(userId: number) {
    const timer = hideTimers[userId];
    if (timer) clearTimeout(timer);
    delete hideTimers[userId];
    const next = { ...revealed };
    delete next[userId];
    revealed = next;
  }

  function secondsLeft(userId: number): number {
    const entry = revealed[userId];
    if (!entry) return 0;
    return Math.min(entry.visibleForS, Math.max(0, Math.ceil((entry.expiresAt - now) / 1000)));
  }

  async function jumpToStudent(e: MouseEvent, userId: number) {
    e.preventDefault();
    if (!filtered.some((r) => r.s.user_id === userId)) {
      filter = 'all';
      search = '';
      await tick();
    }
    const row = document.getElementById(`student-row-${userId}`);
    row?.scrollIntoView?.({ block: 'nearest' });
    row?.focus();
  }

  async function reveal(student: ExamStudentRow) {
    if (busyUsers[student.user_id]) return;
    actionError = '';
    const contestId = id;
    setBusy(student.user_id, true);
    try {
      const out = await onreveal(student);
      if (destroyed || id !== contestId) return;
      refreshTicker();
      const expiresAt = ticker.now + out.visible_for_s * 1000;
      const old = hideTimers[student.user_id];
      if (old) clearTimeout(old);
      revealed = { ...revealed, [student.user_id]: { password: out.password, expiresAt, visibleForS: out.visible_for_s } };
      hideTimers[student.user_id] = setTimeout(() => hideSecret(student.user_id), out.visible_for_s * 1000);
      announce = `Run password shown for ${student.name}`;
      if (!filtered.some((r) => r.s.user_id === student.user_id)) {
        filter = 'all';
        search = '';
      }
      await tick();
      const el = document.getElementById(`seb-secret-${student.user_id}`);
      el?.scrollIntoView?.({ block: 'nearest' });
      el?.focus();
    } catch (e) {
      if (!destroyed && id === contestId) actionError = errorText(e);
    } finally {
      setBusy(student.user_id, false);
    }
  }

  async function raise(student: ExamStudentRow) {
    if (busyUsers[student.user_id]) return;
    actionError = '';
    const contestId = id;
    setBusy(student.user_id, true);
    try {
      await onraise(student);
    } catch (e) {
      if (!destroyed && id === contestId) actionError = errorText(e);
    } finally {
      setBusy(student.user_id, false);
    }
  }

  async function confirmMaster() {
    if (!onconfirmmaster || confirmingMaster) return;
    actionError = '';
    confirmingMaster = true;
    try {
      await onconfirmmaster();
      announce = 'Master code confirmed.';
    } catch (e) {
      actionError = errorText(e);
    } finally {
      confirmingMaster = false;
    }
  }

  function primaryLabel(action: StudentAttention['primaryAction']): string {
    switch (action) {
      case 'let-back':
        return 'Let back in';
      case 'raise':
        return 'Give one more reconnect';
      case 'reveal':
        return 'Show run password';
      case 'browser-mode':
        return 'Browser mode';
      default:
        return '';
    }
  }

  function runPrimary(action: StudentAttention['primaryAction'], s: ExamStudentRow) {
    if (action === 'let-back') onaction('let-back', s);
    else if (action === 'raise') void raise(s);
    else if (action === 'reveal') void reveal(s);
    else if (action === 'browser-mode') onaction('seb-browser-mode', s);
  }

  function showPrimaryButton(att: StudentAttention, s: ExamStudentRow): boolean {
    if (!att.primaryAction) return false;
    if (att.primaryAction === 'reveal' && Boolean(revealed[s.user_id])) return false;
    return true;
  }

  function moreItems(s: ExamStudentRow, att: StudentAttention): RowMenuItem[] {
    const items: RowMenuItem[] = [];
    const primary = showPrimaryButton(att, s) ? att.primaryAction : null;
    if (s.ended && primary !== 'let-back') {
      items.push({ label: 'Let back in', onselect: () => onaction('let-back', s) });
    }
    if (sebRequired && s.run !== null && s.state !== 'finished' && s.state !== 'banned' && !s.ended && primary !== 'raise') {
      items.push({ label: 'Give one more reconnect', onselect: () => void raise(s) });
    }
    if (sebRequired) {
      if (s.seb_browser_mode) {
        items.push({ label: 'Require SEB again', onselect: () => onaction('seb-require-again', s) });
      } else if (primary !== 'browser-mode') {
        items.push({ label: 'Browser mode', onselect: () => onaction('seb-browser-mode', s) });
      }
    }
    if (examMode && s.state !== 'not_started') {
      if (!s.ended && !s.exempt) {
        items.push({ label: 'Change exits allowed', onselect: () => onaction('allowance', s) });
      }
      if (!s.ended && (s.exits > 0 || s.allowed !== examLimit)) {
        items.push({ label: 'Reset exits', onselect: () => onaction('reset-exits', s) });
      }
      if (s.exempt) {
        items.push({ label: 'Remove exemption', onselect: () => onaction('unexempt', s) });
      } else {
        items.push({ label: 'Exempt from full screen', onselect: () => onaction('exempt', s) });
      }
    }
    return items;
  }

  const flagStateText = (state: UnifiedFlag['state']) =>
    state === 'approved' ? 'Approved (suspicious)' : state === 'declined' ? 'Disagreed' : 'Pending';
  const flagStateTone = (state: UnifiedFlag['state']) =>
    state === 'approved' ? 'bad' : state === 'declined' ? 'neutral' : 'wait';

  function showAllAttention() {
    filter = 'attention';
    document.getElementById('exam-students-heading')?.scrollIntoView({ block: 'start' });
  }
</script>

<p class="visually-hidden" role="status" aria-live="polite">{announce}</p>

<header class="dash-head">
  <div class="dash-summary">
    <p class="state-line"><MonoDigits text={stateLine} /></p>
    {#if sebRequired && sebTurnedOff}
      <div class="banner banner-info" role="status">
        <p><strong>Safe Exam Browser is turned off for everyone.</strong> Every student can sit this contest in their normal browser.</p>
      </div>
    {:else if sebRequired && keyUnverified > 0}
      <p class="muted small">
        Safe Exam Browser settings do not match for <MonoDigits text={String(keyUnverified)} /> {keyUnverified === 1 ? 'student' : 'students'}. If most students show this, use Turn off SEB for everyone.
      </p>
    {/if}
    {#if sebRequired && outsideSEB > 0}
      <p class="muted small">
        The sign-in page was opened outside Safe Exam Browser {outsideSEB === 1 ? 'once' : `${outsideSEB} times`}.
      </p>
    {/if}
  </div>
  <div class="action-row dash-actions">
    {#if sebRequired}
      <a class="btn btn-secondary btn-compact" href={`/admin/contests/${encodeURIComponent(id)}/seb-sheet`}>Organiser sheet</a>
    {/if}
    {#if contestControls.length > 0}
      <ExamRowMenu id="exam-contest-controls" label="Contest controls" items={contestControls} />
    {/if}
  </div>
</header>

{#if actionError}
  <p class="field-error" role="alert">{actionError}</p>
{/if}

{#if sebRequired && !sebTurnedOff && isUpcoming}
  <section class="checklist-section" aria-labelledby="exam-checklist-heading">
    <h2 id="exam-checklist-heading">Before the exam starts</h2>
    <div class="panel checklist-panel">
      <p class="checklist-copy">
        Note the master code from the <a href={`/admin/contests/${encodeURIComponent(id)}/seb-sheet`}>organiser sheet</a> before anyone opens Safe Exam Browser. You need it to quit Safe Exam Browser or unlock a relaunch.
      </p>
      {#if masterConfirmedAt}
        <p class="muted small checklist-done" role="status">
          Master code confirmed by {masterConfirmedBy || 'staff'} at <MonoDigits text={formatDateTime(masterConfirmedAt)} />.
        </p>
      {:else if onconfirmmaster}
        <div class="acts">
          <button type="button" class="btn btn-primary btn-compact" disabled={confirmingMaster} onclick={confirmMaster}>
            I have the master code
          </button>
        </div>
      {/if}
    </div>
  </section>
{/if}

<p class="visually-hidden" role="status" aria-live="polite">{attentionCountText}</p>

{#if attentionRows.length > 0}
  <section class="attention-section" aria-labelledby="exam-attention-heading">
    <div class="section-head">
      <h2 id="exam-attention-heading">Needs attention</h2>
      <p class="muted small">
        <MonoDigits text={String(attentionRows.length)} /> {attentionRows.length === 1 ? 'student needs' : 'students need'} attention
      </p>
    </div>
    <div class="panel attention-panel">
      <ul class="attention-list">
        {#each attentionRows.slice(0, 5) as { s, status, att } (s.user_id)}
          <li class="attention-item">
            <div class="attention-info">
              <div class="attention-top">
                <a class="student-link" href={`#student-row-${s.user_id}`} onclick={(e) => void jumpToStudent(e, s.user_id)}>{s.name}</a>
                <Badge tone={status.tone} text={status.label} />
              </div>
              <p class="muted small attention-reason">{att.reason}</p>
            </div>
            <div class="acts">
              {#if showPrimaryButton(att, s)}
                <button
                  type="button"
                  class="btn btn-secondary btn-compact"
                  disabled={Boolean(busyUsers[s.user_id])}
                  onclick={() => runPrimary(att.primaryAction, s)}
                >
                  {primaryLabel(att.primaryAction)} <span class="visually-hidden">for {s.name}</span>
                </button>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
      {#if attentionRows.length > 5}
        <div class="attention-more">
          <button type="button" class="btn btn-link btn-compact" onclick={showAllAttention}>
            Show all {attentionRows.length} needing attention
          </button>
        </div>
      {/if}
    </div>
  </section>
{/if}

<section class="students-section" aria-labelledby="exam-students-heading">
  <div class="section-head">
    <h2 id="exam-students-heading">Students</h2>
  </div>

  <div class="filter-bar">
    <div class="chips" role="group" aria-label="Filter students">
      {#each filterChips as chip (chip.id)}
        <button
          type="button"
          class="btn btn-secondary btn-compact chip"
          aria-pressed={filter === chip.id}
          onclick={() => (filter = chip.id)}
        >
          {chip.label}
        </button>
      {/each}
    </div>
    <div class="search-wrap">
      <label for="exam-student-search" class="visually-hidden">Search students</label>
      <input
        id="exam-student-search"
        class="input search-input"
        type="search"
        autocomplete="off"
        placeholder="Search by name or email"
        bind:value={search}
      />
    </div>
  </div>

  {#if students.length === 0}
    <p class="muted">No student has started yet.</p>
  {:else if filtered.length === 0}
    <p class="muted">No student matches this filter.</p>
  {:else}
    <div class="table-wrap">
      <table class="table table-stack" data-table="students">
        <caption class="visually-hidden">Exam attempts in {contestTitle}</caption>
        <thead>
          <tr>
            <th scope="col">Student</th>
            <th scope="col">Status</th>
            {#if sebRequired}<th scope="col" class="num">Reconnects left</th>{/if}
            {#if examMode}<th scope="col" class="num">Exits</th>{/if}
            <th scope="col">Pending flags</th>
            {#if sebRequired}<th scope="col">Run password</th>{/if}
            <th scope="col"><span class="visually-hidden">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each filtered as { s, status, att } (s.user_id)}
            {@const rev = revealed[s.user_id]}
            {@const rem = rev ? secondsLeft(s.user_id) : 0}
            {@const more = moreItems(s, att)}
            <tr>
              <th scope="row" id={`student-row-${s.user_id}`} tabindex="-1" class="cell-student">
                {s.name}
                <span class="muted small email">{s.email}</span>
              </th>
              <td class="cell-status">
                <span class="lbl">Status </span>
                <Badge tone={status.tone} text={status.label} />
                {#if att.needs && att.reason && !att.reason.endsWith('waiting.') && att.reason !== 'Safe Exam Browser settings do not match.'}
                  <span class="muted small row-note">{att.reason}</span>
                {/if}
                {#if sebRequired && s.run?.key_unverified && !s.seb_browser_mode}
                  <span class="muted small row-note">Safe Exam Browser settings do not match</span>
                {/if}
              </td>
              {#if sebRequired}
                <td class="num cell-reconnects">
                  <span class="lbl">Reconnects left </span>
                  {#if s.run}
                    <MonoDigits text={`${Math.max(0, s.run.reconnect_limit - s.run.reconnects_used)} of ${s.run.reconnect_limit}`} />
                  {:else}
                    <span class="muted">None</span>
                  {/if}
                </td>
              {/if}
              {#if examMode}
                <td class="num cell-exits">
                  <span class="lbl">Exits </span>
                  <MonoDigits text={`${s.exits} of ${s.allowed}`} />
                  {#if s.last_exit_at > 0}
                    <span class="muted small row-note"><MonoDigits text={formatDayTime(s.last_exit_at)} /></span>
                  {/if}
                </td>
              {/if}
              <td class="cell-flags">
                <span class="lbl">Pending flags </span>
                {#if s.pending_flags > 0}
                  <MonoDigits text={String(s.pending_flags)} /> waiting
                {:else}
                  <span class="muted">None</span>
                {/if}
              </td>
              {#if sebRequired}
                <td class="cell-password">
                  <span class="lbl">Run password </span>
                  {#if rev && rem > 0}
                    <span class="secret-wrap">
                      <span class="secret" id={`seb-secret-${s.user_id}`} tabindex="-1">{rev.password}</span>
                      <span class="muted small"><MonoDigits text={`${rem} s`} /></span>
                      <button type="button" class="btn btn-quiet btn-compact" onclick={() => hideSecret(s.user_id)}>
                        Hide <span class="visually-hidden">run password for {s.name}</span>
                      </button>
                    </span>
                  {:else if s.run?.has_password}
                    <button
                      type="button"
                      class="btn btn-quiet btn-compact"
                      disabled={Boolean(busyUsers[s.user_id])}
                      onclick={() => reveal(s)}
                    >
                      Show <span class="visually-hidden">run password for {s.name}</span>
                    </button>
                  {:else}
                    <span class="muted small">None</span>
                  {/if}
                </td>
              {/if}
              <td class="cell-actions">
                <div class="acts">
                  {#if showPrimaryButton(att, s)}
                    <button
                      type="button"
                      class="btn btn-secondary btn-compact"
                      disabled={Boolean(busyUsers[s.user_id])}
                      onclick={() => runPrimary(att.primaryAction, s)}
                    >
                      {primaryLabel(att.primaryAction)} <span class="visually-hidden">for {s.name}</span>
                    </button>
                  {/if}
                  {#if more.length > 0}
                    <ExamRowMenu id={`student-more-${s.user_id}`} srSuffix={` for ${s.name}`} items={more} />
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

<section class="flags-section" aria-labelledby="exam-flags-heading">
  <h2 id="exam-flags-heading">Flags</h2>
  <p class="muted small flags-help">
    <MonoDigits text={String(pendingFlagCount)} /> waiting for review. Auto: set by the contest's incoming flags rule, not by a person.
  </p>
  {#if flagsError}
    <PageState kind="error" message={flagsError} onretry={onretryflags} />
  {:else if flags.length === 0}
    <p class="muted">No flags recorded.</p>
  {:else}
    <div class="table-wrap">
      <table class="table table-stack" data-table="flags">
        <caption class="visually-hidden">Flags in {contestTitle}</caption>
        <thead>
          <tr>
            <th scope="col">Student</th>
            <th scope="col">When</th>
            <th scope="col">What</th>
            <th scope="col">State</th>
            <th scope="col"><span class="visually-hidden">Review</span></th>
          </tr>
        </thead>
        <tbody>
          {#each flags as f (f.key)}
            {@const cleanDetail = f.detail ? plainFlagDetail(f.detail) : ''}
            <tr>
              <th scope="row">
                {#if f.user_id !== null}
                  <a class="student-link" href={`#student-row-${f.user_id}`} onclick={(e) => void jumpToStudent(e, f.user_id!)}>{f.name}</a>
                {:else}
                  {f.name}
                {/if}
                <span class="muted small email">{f.email}</span>
                {#if f.cap_reached}
                  <span class="muted small cap-note">Cap reached: later flags were not stored</span>
                {/if}
              </th>
              <td><span class="lbl">When </span><MonoDigits text={formatDateTime(f.at)} /></td>
              <td>
                <span class="lbl">What </span>{f.what}
                {#if cleanDetail || f.reason}
                  <details class="flag-details">
                    <summary class="muted small">Details</summary>
                    {#if cleanDetail}<p class="muted small detail-line">{cleanDetail}</p>{/if}
                    {#if f.reason}<p class="muted small detail-line">Reason: {f.reason}</p>{/if}
                  </details>
                {/if}
              </td>
              <td>
                <span class="lbl">State </span>
                <span class="state-badges">
                  <Badge tone={flagStateTone(f.state)} text={flagStateText(f.state)} />
                  {#if f.auto}
                    <Badge tone="muted" text="Auto" />
                  {/if}
                </span>
                {#if f.state !== 'pending' && f.reviewer && f.reviewer !== 'None' && f.reviewer !== 'Auto'}
                  <span class="muted small row-note">{f.reviewer}</span>
                {/if}
              </td>
              <td>
                <div class="acts">
                  {#if f.state === 'pending'}
                    <button type="button" class="btn btn-secondary btn-compact" onclick={() => onreviewflag(f, 'approve')}>
                      Approve flag <span class="visually-hidden">for {f.name}</span>
                    </button>
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => onreviewflag(f, 'decline')}>
                      Disagree with flag <span class="visually-hidden">for {f.name}</span>
                    </button>
                  {:else if isAdmin && f.source === 'exam'}
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => onreviewflag(f, 'edit')}>
                      Edit review <span class="visually-hidden">for {f.name}</span>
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
  <p class="muted small flags-footer">A flag is evidence for staff, never a verdict.</p>
</section>

<style>
  .dash-head {
    display: flex;
    flex-wrap: wrap;
    align-items: start;
    justify-content: space-between;
    gap: var(--space-4);
    margin-top: var(--space-5);
    padding-bottom: var(--space-4);
    border-bottom: var(--rule) solid var(--line);
  }

  .dash-summary {
    display: grid;
    gap: var(--space-2);
    max-width: var(--measure-wide);
  }

  .state-line {
    font-size: var(--fs-2);
    font-weight: 500;
    margin: 0;
  }

  .dash-actions {
    flex: none;
  }

  .section-head {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    justify-content: space-between;
    gap: var(--space-2);
  }

  .checklist-section,
  .attention-section,
  .students-section,
  .flags-section {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-6);
  }

  .checklist-panel {
    display: grid;
    gap: var(--space-3);
    padding: var(--space-4);
    border: var(--rule) solid var(--line);
    background: var(--surface);
  }

  .checklist-copy,
  .checklist-done {
    margin: 0;
  }

  .attention-panel {
    padding: 0;
    border: var(--rule) solid var(--line);
    background: var(--surface);
  }

  .attention-list {
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .attention-item {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding: var(--space-3) var(--space-4);
    border-bottom: var(--rule) solid var(--line);
  }

  .attention-item:last-child {
    border-bottom: 0;
  }

  .attention-info {
    display: grid;
    gap: var(--space-1);
    min-width: 0;
  }

  .attention-top {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .attention-reason {
    margin: 0;
  }

  .attention-more {
    padding: var(--space-2) var(--space-3);
    border-top: var(--rule) solid var(--line);
  }

  .student-link {
    font-weight: 500;
  }

  .filter-bar {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .chip[aria-pressed='true'] {
    border-color: var(--act);
    background: var(--act-tint);
    color: var(--act);
  }

  .search-wrap {
    flex: 1 1 14rem;
    max-width: 22rem;
  }

  .search-input {
    font-size: var(--fs-0);
  }

  .email,
  .row-note,
  .cap-note {
    display: block;
    font-weight: normal;
  }

  .secret-wrap {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .secret {
    font-family: var(--font-mono);
    font-size: var(--mono-optical);
  }

  .acts {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-2);
  }

  .state-badges {
    display: inline-flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }

  .flag-details {
    margin-top: var(--space-1);
  }

  .flag-details summary {
    cursor: pointer;
    display: inline-flex;
    align-items: center;
  }

  .detail-line {
    margin: var(--space-1) 0 0;
  }

  .flags-help,
  .flags-footer {
    margin: 0;
  }

  .lbl {
    display: none;
    color: var(--ink-muted);
  }

  @media (width < 768px) {
    .lbl {
      display: inline;
    }

    .table-stack .num {
      text-align: start;
    }

    .search-wrap {
      flex-basis: 100%;
      max-width: none;
    }

    .attention-item {
      padding: var(--space-3);
    }
  }
</style>
