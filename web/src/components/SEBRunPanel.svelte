<!--
  SEBRunPanel: the student's way into a Safe Exam Browser contest from their
  normal browser (v3.0.0 stage C, V300-75). The student makes a run password
  (8 to 128 characters, used once), then opens the contest in Safe Exam
  Browser and signs in there with their college email and that password.
  A new run password replaces any unused one; the server allows 5 an hour
  and answers 429 with retry_after_s past that. On mount it asks
  GET /api/contests/:slug/seb/run so a reload still says a password is
  waiting. The password itself never comes back from the server.
  While the 10-minute file token lasts, the panel shows "Open in Safe Exam
  Browser", a sebs:// link that fetches the file once (V300-77). Students never
  download the file; staff can, as a fallback.
  Props: slug, the contest's slug.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import MonoDigits from './MonoDigits.svelte';
  import { errorText, getJSON, sendJSON } from '../lib/api';
  import { formatDayTime } from '../lib/format';
  import { sebOpenLink } from '../lib/seb';
  import { ticker, useTicker } from '../lib/ticker.svelte';

  let { slug }: { slug: string } = $props();

  const MIN = 8;
  const MAX = 128;
  let password = $state('');
  let busy = $state(false);
  let error = $state('');
  let madeAt = $state<number | null>(null);
  let fileToken = $state('');
  let tokenExpires = $state(0);
  const openLink = $derived(fileToken && tokenExpires > ticker.now ? sebOpenLink(location.host, slug, fileToken) : '');
  const api = $derived(`/api/contests/${encodeURIComponent(slug)}/seb`);
  const length = $derived([...password].length);

  onMount(() => useTicker());

  onMount(async () => {
    try {
      const out = await getJSON<{ run: { made_at: number; file_token?: string; file_token_expires_at?: number } | null }>(`${api}/run`);
      madeAt = out.run?.made_at ?? null;
      fileToken = out.run?.file_token ?? '';
      tokenExpires = out.run?.file_token_expires_at ?? 0;
    } catch {
      // The panel still works without it: the student can make a new one.
    }
  });

  async function make(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    if (length < MIN || length > MAX) {
      error = `Use ${MIN} to ${MAX} characters.`;
      return;
    }
    busy = true;
    error = '';
    try {
      const out = await sendJSON<{ made_at: number; file_token?: string; file_token_expires_at?: number }>('POST', `${api}/run-password`, { password });
      madeAt = out.made_at;
      fileToken = out.file_token ?? '';
      tokenExpires = out.file_token_expires_at ?? 0;
      password = '';
    } catch (err) {
      error = errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<section class="seb-run" aria-labelledby="seb-run-title">
  <h2 id="seb-run-title">Safe Exam Browser</h2>
  <p>The problems open only in Safe Exam Browser. Make a run password here, then sign in with it inside Safe Exam Browser. It works once, for this contest only.</p>
  <form class="make" onsubmit={make} novalidate>
    <div class="field">
      <label for="seb-run-password">Run password</label>
      <input id="seb-run-password" type="password" autocomplete="new-password" maxlength={MAX * 2} bind:value={password} aria-describedby="seb-run-help" />
      <p id="seb-run-help" class="field-help">{MIN} to {MAX} characters. Not one you use anywhere else.</p>
    </div>
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    <p><button class="btn btn-secondary" type="submit" disabled={busy || password === ''}>{madeAt ? 'Make a new run password' : 'Make run password'}</button></p>
  </form>
  <p class="muted small" aria-live="polite">
    {#if madeAt}
      Run password made at <MonoDigits text={formatDayTime(madeAt)} />. Open the contest in Safe Exam Browser and type it with your college email. A new one replaces it.
    {:else}
      Make a run password, then open Safe Exam Browser from the link here. If Safe Exam Browser closes, come back here and make a new run password.
    {/if}
  </p>
  {#if openLink}
    <p><a class="btn btn-primary" href={openLink}>Open in Safe Exam Browser</a></p>
    <p class="muted small">The link works once and for 10 minutes. If it stops working, make a new run password. If it still fails, ask room staff for the file.</p>
  {:else if madeAt}
    <p class="muted small">The link has been used or has expired. Make a new run password to get a new one.</p>
  {/if}
</section>

<style>
  .seb-run {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-5);
    padding-top: var(--space-4);
    border-top: var(--rule) solid var(--line);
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
