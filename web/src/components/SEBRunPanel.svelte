<!--
  SEBRunPanel: the student's way into a Safe Exam Browser contest from their
  normal browser (v3.0.0 stage C and H3, V300-75, V300-94, F2, F3, F4). In
  start mode it lets the student make a run password (8 to 128 characters, used
  once) and open the contest via a one-use sebs:// link. In rejoin mode it
  shows remaining reconnects ("N of M reconnects left"), blocks at 0 left with
  "Ask room staff" and a Check again button, and offers a fresh run password
  and reopen link while reconnects remain. A used or expired link says so
  plainly ("Link used. If Safe Exam Browser did not open, make a new run
  password.") because macOS SEB shows "opening settings failed" on reuse.
  Props: slug (the contest's slug), mode ('start' | 'rejoin', default 'start').
-->
<script lang="ts">
  import { onMount, tick } from 'svelte';
  import MonoDigits from './MonoDigits.svelte';
  import { polite } from '../lib/announce.svelte';
  import { errorText, getJSON, sendJSON } from '../lib/api';
  import { formatDayTime } from '../lib/format';
  import {
    sebLinkState,
    sebOpenLink,
    sebReconnectsLeft,
    sebReconnectsLine,
    type SEBLinkState,
    type SEBStudentRun,
  } from '../lib/seb';
  import { ticker, useTicker } from '../lib/ticker.svelte';

  let { slug, mode = 'start' }: { slug: string; mode?: 'start' | 'rejoin' } = $props();

  const MIN = 8;
  const MAX = 128;
  let password = $state('');
  let busy = $state(false);
  let checking = $state(false);
  let loaded = $state(false);
  let hasStatus = $state(false);
  let refreshError = $state('');
  let error = $state('');
  let run = $state<SEBStudentRun['run']>(null);
  let reconnectsUsed = $state(0);
  let reconnectLimit = $state(2);
  let signedIn = $state(false);
  let openLinkEl: HTMLAnchorElement | undefined = $state();
  let reqId = 0;

  const api = $derived(`/api/contests/${encodeURIComponent(slug)}/seb`);
  const length = $derived([...password].length);
  const linkState = $derived(sebLinkState(run, ticker.now));
  const openLink = $derived(linkState === 'open' && run?.file_token ? sebOpenLink(location.host, slug, run.file_token) : '');
  const reconnectsLeft = $derived(sebReconnectsLeft(reconnectsUsed, reconnectLimit));
  const showReconnects = $derived(hasStatus && (mode === 'rejoin' || signedIn));
  const outOfReconnects = $derived(showReconnects && reconnectsLeft === 0);

  let prevLinkState: SEBLinkState | null = null;
  $effect(() => {
    if (!loaded) return;
    const next = linkState;
    if (prevLinkState !== null && prevLinkState !== next) {
      if (next === 'used') polite('Link used. If Safe Exam Browser did not open, make a new run password.');
      else if (next === 'expired') polite('Link expired. If Safe Exam Browser did not open, make a new run password.');
    }
    prevLinkState = next;
  });

  async function refresh() {
    if (checking) return;
    const id = ++reqId;
    checking = true;
    try {
      const out = await getJSON<SEBStudentRun>(`${api}/run`);
      if (id !== reqId || busy) return;
      refreshError = '';
      hasStatus = true;
      run = out.run ?? null;
      if (typeof out.reconnects_used === 'number') reconnectsUsed = out.reconnects_used;
      if (typeof out.reconnect_limit === 'number') reconnectLimit = out.reconnect_limit;
      if (typeof out.signed_in === 'boolean') signedIn = out.signed_in;
    } catch (err) {
      if (id !== reqId || busy) return;
      refreshError = errorText(err);
    } finally {
      checking = false;
      loaded = true;
    }
  }

  onMount(() => {
    const stopTicker = useTicker();
    void refresh();
    const onVisible = () => {
      if (document.visibilityState === 'visible' && !busy) void refresh();
    };
    document.addEventListener('visibilitychange', onVisible);
    return () => {
      stopTicker();
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  async function make(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    if (length < MIN || length > MAX) {
      error = `Use ${MIN} to ${MAX} characters.`;
      return;
    }
    ++reqId;
    busy = true;
    error = '';
    try {
      const out = await sendJSON<{ made_at: number; file_token?: string; file_token_expires_at?: number }>('POST', `${api}/run-password`, { password });
      run = {
        made_at: out.made_at,
        file_token: out.file_token ?? '',
        file_token_expires_at: out.file_token_expires_at ?? 0,
      };
      password = '';
      prevLinkState = sebLinkState(run, ticker.now);
      polite(
        out.file_token
          ? `Run password made at ${formatDayTime(out.made_at)}. This link works once and for 10 minutes.`
          : `Run password made at ${formatDayTime(out.made_at)}.`,
      );
      await tick();
      openLinkEl?.focus();
    } catch (err) {
      error = errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<section class="seb-run" aria-labelledby="seb-run-title">
  <h2 id="seb-run-title">{mode === 'rejoin' ? 'Rejoin in Safe Exam Browser' : 'Open in Safe Exam Browser'}</h2>

  {#if !loaded}
    <p class="muted" role="status">Checking Safe Exam Browser status</p>
  {:else}
    {#if showReconnects}
      <p class="reconnects" class:reconnects-zero={outOfReconnects} aria-live="polite">
        <MonoDigits text={sebReconnectsLine(reconnectsUsed, reconnectLimit)} />
      </p>
    {/if}

    {#if outOfReconnects}
      <p>You have used all your reconnects. Ask room staff to give you another reconnect, or to switch you to browser mode.</p>
      {#if refreshError}<p class="field-error" role="alert">{refreshError}</p>{/if}
      <p><button class="btn btn-secondary" type="button" disabled={checking} onclick={() => void refresh()}>Check again</button></p>
    {:else}
      {#if refreshError}
        <p class="field-error" role="alert">{refreshError}</p>
        <p><button class="btn btn-secondary" type="button" disabled={checking} onclick={() => void refresh()}>Check again</button></p>
      {/if}
      <p>
        {#if mode === 'rejoin'}
          Your exam is running in Safe Exam Browser. Make a new run password here, then reopen Safe Exam Browser to continue.
        {:else}
          This exam opens only in Safe Exam Browser. Make a run password here, then open Safe Exam Browser and sign in with your college email and that password.
        {/if}
      </p>

      {#if linkState === 'open' && openLink}
        <p>
          <a class="btn btn-primary" href={openLink} bind:this={openLinkEl}>
            {mode === 'rejoin' ? 'Reopen in Safe Exam Browser' : 'Open in Safe Exam Browser'}
          </a>
        </p>
        <p class="muted small">
          {#if run}
            Run password made at <MonoDigits text={formatDayTime(run.made_at)} />. This link works once and for 10 minutes. If Safe Exam Browser does not open, make a new run password below. If it still fails, ask room staff for the file.
          {/if}
        </p>
      {:else if linkState === 'used'}
        <p class="link-notice">Link used. If Safe Exam Browser did not open, make a new run password.</p>
      {:else if linkState === 'expired'}
        <p class="link-notice">Link expired. If Safe Exam Browser did not open, make a new run password.</p>
      {/if}

      <form class="make" onsubmit={make} novalidate>
        <div class="field">
          <label for="seb-run-password">Run password</label>
          <input
            id="seb-run-password"
            class="input"
            type="password"
            autocomplete="new-password"
            maxlength={MAX * 2}
            bind:value={password}
            aria-invalid={error ? 'true' : undefined}
            aria-describedby={error ? 'seb-run-help seb-run-error' : 'seb-run-help'}
          />
          <p id="seb-run-help" class="field-help">{MIN} to {MAX} characters. Not one you use anywhere else.</p>
        </div>
        {#if error}<p id="seb-run-error" class="field-error" role="alert">{error}</p>{/if}
        <p>
          <button class="btn" class:btn-primary={linkState !== 'open'} class:btn-secondary={linkState === 'open'} type="submit" disabled={busy || password === ''}>
            {run ? 'Make a new run password' : 'Make run password'}
          </button>
        </p>
      </form>

      {#if run && linkState !== 'open'}
        <p class="muted small">
          Run password made at <MonoDigits text={formatDayTime(run.made_at)} />. A new run password replaces it.
        </p>
      {/if}
      <p class="muted small">
        If Safe Exam Browser closes unexpectedly, it will ask for a staff code when you reopen it. Ask room staff.
      </p>
    {/if}
  {/if}
</section>

<style>
  .seb-run {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-4);
    padding-top: var(--space-4);
    border-top: var(--rule) solid var(--line);
  }

  .reconnects {
    font-weight: 600;
  }

  .reconnects-zero {
    padding: var(--space-3);
    border: var(--rule) solid var(--bad);
    background: var(--bad-tint);
    color: var(--bad);
  }

  .link-notice {
    padding: var(--space-3);
    border: var(--rule) solid var(--part);
    background: var(--part-tint);
    color: var(--ink);
  }

  .make {
    display: grid;
    gap: var(--space-2);
  }

  .field {
    display: grid;
    gap: var(--space-1);
    max-width: var(--measure-narrow);
  }
</style>
