<!--
  ContestExam: the organiser's Exam page for one contest, at
  /admin/contests/{id}/exam (lazy, staff only, linked from the Exam tab). One
  table row per student who started: state, exits used of allowed, the last
  exit, how many signs were recorded and when the attempt ended. "Needs
  attention" keeps the students who were ended early, left full screen in the
  last 5 minutes or have a sign. Signs are signs, not proof. Per student:
  "Let back in" (an ended attempt; a reason, 0 to 20 exits allowed and optional
  extra minutes), "Change exits allowed" (open non-exempt attempt; from exits
  already used to 20), "Reset exits", "Exempt from full screen" and "Remove
  exemption". For the contest: "Switch to record only" and "Switch to end the
  attempt". Every action asks for a reason of 10 to 500 characters that staff
  read. The list refreshes on a timer, because exits are recorded as they happen.

  Props: `id`, the contest number from the route.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import ContestAdminNav from '../components/ContestAdminNav.svelte';
  import Dialog from '../components/Dialog.svelte';
  import MonoDigits from '../components/MonoDigits.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PageState from '../components/PageState.svelte';
  import { ApiError, errorText, getJSON, isSignedOut, sendJSON } from '../lib/api';
  import type { AdminContest } from '../lib/contests';
  import { formatDateTime } from '../lib/format';
  import { setTitle } from '../lib/head';
  import { loader } from '../lib/loader.svelte';
  import { organises } from '../lib/roles';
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
  }
  interface ExamData {
    exam_mode: boolean;
    limit: number;
    on_limit: 'end' | 'record';
    students: Student[];
  }
  type Action = 'let-back' | 'allowance' | 'reset-exits' | 'exempt' | 'unexempt' | 'on-limit';

  const RECENT_MS = 5 * 60_000;
  const REFRESH_MS = 15_000;

  let { id }: { id: string } = $props();

  let contest = $state.raw<AdminContest | null>(null);
  let data = $state.raw<ExamData | null>(null);
  let loadError = $state('');
  let attentionOnly = $state(false);

  const isOrganiser = $derived(organises(session.user?.role));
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
    } catch (e) {
      if (!isSignedOut(e) && page.live) loadError = errorText(e);
    }
  }

  async function load() {
    await page.load();
    if (page.state === 'ready') await loadExam();
  }

  const needsAttention = (s: Student, now: number) => s.ended || s.signs > 0 || (s.last_exit_at > 0 && now - s.last_exit_at <= RECENT_MS);
  const shown = $derived((data?.students ?? []).filter((s) => !attentionOnly || needsAttention(s, ticker.now)));
  const stateWord = (s: Student) => {
    if (s.state === 'banned') return 'Banned';
    if (s.state === 'finished') return 'Finished';
    if (s.state === 'not_started') return 'Not started';
    if (s.state === 'ended_early' || s.ended) return 'Ended early';
    return s.exempt ? 'Exempt' : 'In the exam';
  };
  const signsText = (n: number) => (n === 0 ? 'None' : n === 1 ? '1 sign' : `${n} signs`);

  // The dialog for the action on one student, or on the contest.
  let acting = $state<{ action: Action; student: Student | null } | null>(null);
  let reason = $state('');
  let extra = $state('');
  let exits = $state('1');
  let error = $state('');
  let busy = $state(false);

  const WORDS: Record<Action, string> = {
    'let-back': 'Let back in',
    allowance: 'Change exits allowed',
    'reset-exits': 'Reset exits',
    exempt: 'Exempt from full screen',
    unexempt: 'Remove exemption',
    'on-limit': '',
  };
  const word = $derived(acting ? (acting.action === 'on-limit' ? (data?.on_limit === 'record' ? 'Switch to end the attempt' : 'Switch to record only') : WORDS[acting.action]) : '');
  const dialogTitle = $derived(acting?.student ? `${word} ${acting.student.name}` : word);

  function open(action: Action, student: Student | null) {
    acting = { action, student };
    reason = '';
    extra = '';
    exits = action === 'allowance' && student ? String(student.allowed) : '1';
    error = '';
  }

  const HELP: Record<Action, string> = {
    'let-back': 'The attempt opens again and the exit count starts again. Staff read the reason; the student is not shown it.',
    allowance: 'Changes how many exits this student may use without resetting exits already used. Staff read the reason; the student is not shown it.',
    'reset-exits': 'The exit count starts again at the contest limit.',
    exempt: 'For a device that cannot go full screen, or an accommodation. The one window and dev tools rules still apply.',
    unexempt: 'The student has to stay in full screen again.',
    'on-limit': '',
  };

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!acting || busy) return;
    const why = reason.trim();
    if (why.length < 10 || why.length > 500) {
      error = 'Write a reason of 10 to 500 characters.';
      return;
    }
    const { action, student } = acting;
    let method: 'POST' | 'PUT' = 'POST';
    let path = '';
    let body: Record<string, unknown> = { reason: why };
    if (action === 'on-limit') {
      method = 'PUT';
      path = '/exam/on-limit';
      body = { on_limit: data?.on_limit === 'record' ? 'end' : 'record', reason: why };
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
      showToast(`${word}${student ? `: ${student.name}` : ''}`);
      acting = null;
      await loadExam();
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return;
      error = errorText(e);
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
  <ContestAdminNav {id} slug={contest.slug} title={contest.title} state={contest.state} published={contest.published} exam={contest.exam_mode} current="exam" />

  {#if loadError}
    <PageState kind="error" message={loadError} onretry={loadExam} />
  {:else if !data}
    <PageState kind="loading" message="Loading the exam attempts" />
  {:else if !data.exam_mode}
    <p class="muted">Exam mode is off for this contest. Turn it on in Setup before the contest starts.</p>
  {:else}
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
                <td>{stateWord(s)}</td>
                <td class="num"><span class="lbl">Exits </span><MonoDigits text={`${s.exits} of ${s.allowed}`} /></td>
                <td><span class="lbl">Last exit </span>{#if s.last_exit_at}<MonoDigits text={formatDateTime(s.last_exit_at)} />{:else}None{/if}</td>
                <td><span class="lbl">Signs </span>{signsText(s.signs)}</td>
                <td><span class="lbl">Ended </span>{#if s.ended_at}<MonoDigits text={formatDateTime(s.ended_at)} />{:else}Not ended{/if}</td>
                <td class="acts">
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
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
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
        {:else}
          <p class="field-help">{HELP[acting.action]}</p>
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
          <button type="submit" class="btn btn-primary" disabled={busy}>{word}</button>
          <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => (acting = null)}>Cancel</button>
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
