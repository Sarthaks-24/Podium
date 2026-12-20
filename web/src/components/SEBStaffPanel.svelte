<!--
  SEBStaffPanel: the live Safe Exam Browser part of the staff exam page
  (v3.0.0 stage E). It loads GET /api/admin/contests/:id/seb and shows one
  sentence of state, the stuck list first with a fix button on each row
  (reasons come from lib/seb.ts stuckReason, the one table, V300-28), then
  the SEB flags with Approve and Disagree, which take a reason like exam flags.
  A run password stays hidden until staff choose Show; the server writes an
  audit row for every reveal and the password hides again after
  visible_for_s. Staff copy says "heartbeats stopped", never "quit" (V300-43).
  Props: id, the contest id; browserMode, the number of students in browser
  mode; onbrowsermode, called with a student to open the parent's browser
  mode dialog; reload, a number the parent bumps to make the panel reload.
-->
<script lang="ts">
  import { onMount, tick } from 'svelte';
  import Badge from './Badge.svelte';
  import Dialog from './Dialog.svelte';
  import MonoDigits from './MonoDigits.svelte';
  import { errorText, getJSON, isSignedOut, sendJSON } from '../lib/api';
  import { formatDayTime } from '../lib/format';
  import { LiveSubscription } from '../lib/stream';
  import { SEB_STAFF_EVENTS, sebEventForContest, sebFlagText, sebStateLine, stuckReason, type SEBFlag, type SEBOverview, type SEBRun } from '../lib/seb';
  import { ticker, useTicker } from '../lib/ticker.svelte';
  import { showToast } from '../lib/toast.svelte';

  let {
    id,
    browserMode,
    onbrowsermode,
    reload = 0,
  }: { id: string; browserMode: number; onbrowsermode: (s: { user_id: number; name: string; email: string }) => void; reload?: number } = $props();

  const base = $derived(`/api/admin/contests/${encodeURIComponent(id)}/seb`);
  let data = $state.raw<SEBOverview | null>(null);
  let loadError = $state('');
  let revealed = $state<Record<number, string>>({});
  let revealedPin = $state<Record<number, string>>({});
  let revealError = $state('');
  let announce = $state('');
  let hideTimers: ReturnType<typeof setTimeout>[] = [];
  let reviewing = $state<{ flag: SEBFlag; state: 'approved' | 'declined' } | null>(null);
  let reason = $state('');
  let reviewError = $state('');
  let busy = $state(false);

  async function load() {
    try {
      data = await getJSON<SEBOverview>(base);
      loadError = '';
    } catch (e) {
      if (!isSignedOut(e)) loadError = errorText(e);
    }
  }

  function hideLater(fn: () => void, seconds: number) {
    hideTimers.push(setTimeout(fn, seconds * 1000));
  }

  async function showRevealed(key: string) {
    announce = key === 'password' ? 'Run password shown' : 'Exit PIN shown';
    await tick();
    document.getElementById(key === 'password' ? `seb-secret-${lastRevealed}` : `seb-pin-${lastRevealed}`)?.focus();
  }
  let lastRevealed = 0;

  onMount(() => {
    const stop = useTicker();
    const every = setInterval(load, 15_000);
    // Reconnects and flags arrive at once; the 15 second reload is the fallback.
    const stream = new LiveSubscription({
      events: [...SEB_STAFF_EVENTS],
      onEvent: (_type, d) => {
        if (sebEventForContest(d, id)) void load();
      },
      onReconnect: () => void load(),
      poll: () => undefined,
    });
    stream.start();
    return () => {
      stop();
      stream.stop();
      clearInterval(every);
      for (const t of hideTimers) clearTimeout(t);
      hideTimers = [];
    };
  });
  // A new contest starts with nothing revealed and no pending hide timers.
  $effect(() => {
    void id;
    revealed = {};
    revealedPin = {};
    announce = '';
    for (const t of hideTimers) clearTimeout(t);
    hideTimers = [];
  });
  $effect(() => {
    void reload;
    void base;
    load();
  });

  const stuck = $derived(
    (data?.runs ?? [])
      .map((run) => ({ run, s: stuckReason(run, ticker.now, formatDayTime) }))
      .filter((x): x is { run: SEBRun; s: NonNullable<typeof x.s> } => x.s !== null),
  );
  const pending = $derived((data?.flags ?? []).filter((f) => f.state === 'pending'));

  async function reveal(run: SEBRun) {
    revealError = '';
    try {
      const out = await sendJSON<{ password: string; visible_for_s: number }>('POST', `${base}/${run.user_id}/run-password/reveal`);
      revealed = { ...revealed, [run.user_id]: out.password };
      hideLater(() => {
        const rest = { ...revealed };
        delete rest[run.user_id];
        revealed = rest;
      }, out.visible_for_s);
      lastRevealed = run.user_id;
      void showRevealed('password');
    } catch (e) {
      revealError = errorText(e);
    }
  }

  async function raise(run: SEBRun) {
    revealError = '';
    try {
      await sendJSON('POST', `${base}/${run.user_id}/reconnects/raise`);
      showToast(`One more reconnect: ${run.name}`);
      await load();
    } catch (e) {
      revealError = errorText(e);
    }
  }

  async function revealPin(run: SEBRun) {
    revealError = '';
    try {
      const out = await sendJSON<{ pin: string; visible_for_s: number }>('POST', `${base}/${run.user_id}/exit-pin/reveal`);
      revealedPin = { ...revealedPin, [run.user_id]: out.pin };
      hideLater(() => {
        const rest = { ...revealedPin };
        delete rest[run.user_id];
        revealedPin = rest;
      }, out.visible_for_s);
      lastRevealed = run.user_id;
      void showRevealed('pin');
    } catch (e) {
      revealError = errorText(e);
    }
  }

  async function submitReview(e: SubmitEvent) {
    e.preventDefault();
    if (!reviewing || busy) return;
    const why = reason.trim();
    if (why.length < 10 || why.length > 500) {
      reviewError = 'Write a reason of 10 to 500 characters.';
      return;
    }
    busy = true;
    reviewError = '';
    try {
      await sendJSON('POST', `${base}/flags/${reviewing.flag.id}/review`, { state: reviewing.state, reason: why });
      showToast(reviewing.state === 'approved' ? 'Flag approved' : 'Disagreed with flag');
      reviewing = null;
      await load();
    } catch (err) {
      reviewError = errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<p class="visually-hidden" role="status" aria-live="polite">{announce}</p>

{#if loadError}
  <p class="field-error" role="alert">{loadError}</p>
{:else if data}
  <p>{sebStateLine(data, browserMode)}{#if data.outside_seb > 0} The sign-in page was opened outside Safe Exam Browser {data.outside_seb === 1 ? 'once' : `${data.outside_seb} times`}.{/if}</p>
  {#if data.key_unverified > 0}
    <p class="muted small">Key unverified means Safe Exam Browser did not send the expected key. If most students show it, the settings in their copy differ: use Turn off SEB for everyone.</p>
  {/if}

  <p class="muted small"><a href={`/admin/contests/${encodeURIComponent(id)}/seb-sheet`}>Open the organiser sheet</a> for the master code and the outage and crash steps. Opening it is logged.</p>

  <h3 class="sub">Stuck</h3>
  {#if stuck.length === 0}
    <p class="muted">Nobody is stuck.</p>
  {:else}
    {#if revealError}<p class="field-error" role="alert">{revealError}</p>{/if}
    <div class="table-wrap">
      <table class="table table-stack">
        <caption class="visually-hidden">Students who may need help with Safe Exam Browser</caption>
        <thead>
          <tr><th scope="col">Student</th><th scope="col">What happened</th><th scope="col"><span class="visually-hidden">Fix</span></th></tr>
        </thead>
        <tbody>
          {#each stuck as { run, s } (run.user_id)}
            <tr>
              <th scope="row">{run.name}<span class="muted small email">{run.email}</span></th>
              <td><span class="lbl">What happened </span>{s.reason}{#if run.key_unverified} <Badge text="Key unverified" />{/if}</td>
              <td>
                <div class="acts">
                  {#if revealed[run.user_id]}
                    <span class="secret" id={`seb-secret-${run.user_id}`} tabindex="-1">{revealed[run.user_id]}</span>
                  {:else if run.has_password}
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => reveal(run)}>Show run password<span class="visually-hidden"> for {run.name}</span></button>
                  {/if}
                  {#if revealedPin[run.user_id]}
                    <span class="secret" id={`seb-pin-${run.user_id}`} tabindex="-1">{revealedPin[run.user_id]}</span>
                  {:else if run.has_pin}
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => revealPin(run)}>Show exit PIN<span class="visually-hidden"> for {run.name}</span></button>
                  {/if}
                  {#if s.raise}
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => raise(run)}>Give one more reconnect<span class="visually-hidden"> to {run.name}</span></button>
                  {/if}
                  <button type="button" class="btn btn-quiet btn-compact" onclick={() => onbrowsermode(run)}>Browser mode<span class="visually-hidden"> for {run.name}</span></button>
                </div>
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  <h3 class="sub">Flags</h3>
  {#if data.flags.length === 0}
    <p class="muted">No Safe Exam Browser flags.</p>
  {:else}
    <p class="muted small">{pending.length} waiting for review. A flag is evidence for staff, never a verdict.</p>
    <div class="table-wrap">
      <table class="table table-stack">
        <caption class="visually-hidden">Safe Exam Browser flags</caption>
        <thead>
          <tr><th scope="col">Student</th><th scope="col">Flag</th><th scope="col">When</th><th scope="col"><span class="visually-hidden">Review</span></th></tr>
        </thead>
        <tbody>
          {#each data.flags as f (f.id)}
            <tr>
              <th scope="row">{f.name}<span class="muted small email">{f.email}</span></th>
              <td><span class="lbl">Flag </span>{sebFlagText(f.kind)}<span class="muted small detail">{f.detail}</span></td>
              <td><span class="lbl">When </span><MonoDigits text={formatDayTime(f.created_at)} /></td>
              <td>
                {#if f.state === 'pending'}
                  <div class="acts">
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => { reviewing = { flag: f, state: 'approved' }; reason = ''; reviewError = ''; }}>Approve<span class="visually-hidden"> flag for {f.name}</span></button>
                    <button type="button" class="btn btn-quiet btn-compact" onclick={() => { reviewing = { flag: f, state: 'declined' }; reason = ''; reviewError = ''; }}>Disagree<span class="visually-hidden"> with flag for {f.name}</span></button>
                  </div>
                {:else}
                  <Badge text={f.state === 'approved' ? 'Approved (suspicious)' : 'Disagreed'} />
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
{/if}

<Dialog open={reviewing !== null} onclose={() => (reviewing = null)} {busy} title={reviewing ? `${reviewing.state === 'approved' ? 'Approve flag' : 'Disagree with flag'}: ${reviewing.flag.name}` : ''} closeLabel="Close">
  {#if reviewing}
    <form class="form" novalidate onsubmit={submitReview}>
      <p class="field-help">{sebFlagText(reviewing.flag.kind)}. {reviewing.flag.detail}</p>
      <div class="field">
        <label for="seb-flag-reason">Reason</label>
        <textarea id="seb-flag-reason" class="input" rows="3" aria-required="true" bind:value={reason}></textarea>
        <p class="field-help">10 to 500 characters. Staff read this. The student is not shown it.</p>
      </div>
      {#if reviewError}<p class="field-error" role="alert">{reviewError}</p>{/if}
      <div class="actions">
        <button type="submit" class="btn btn-primary" disabled={busy}>{reviewing.state === 'approved' ? 'Approve flag' : 'Disagree with flag'}</button>
        <button type="button" class="btn btn-quiet" disabled={busy} onclick={() => (reviewing = null)}>Cancel</button>
      </div>
    </form>
  {/if}
</Dialog>

<style>
  .sub {
    margin-top: var(--space-3);
    font-size: var(--fs-1);
  }

  .email,
  .detail {
    display: block;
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

  .secret {
    font-family: var(--font-mono);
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
