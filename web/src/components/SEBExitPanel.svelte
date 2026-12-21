<!--
  SEBExitPanel: plain exit from Safe Exam Browser once the student's exam is
  over (submit, time up or contest end; V300-90, V300-91). Renders inside Safe
  Exam Browser only, retries a few times if the server still reports plain false
  (clock skew), shows an error with Try again if the fetch fails, and keeps the
  Leave Safe Exam Browser button usable after a cancelled quit confirmation.
  Props: slug, the contest's slug.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import { errorText, getJSON, sendJSON } from '../lib/api';
  import type { SEBExitInfo } from '../lib/seb';

  const MAX_LOAD_ATTEMPTS = 4;
  const RETRY_DELAY_MS = 1500;

  let { slug }: { slug: string } = $props();

  let info = $state<SEBExitInfo | null>(null);
  let loading = $state(false);
  let loadError = $state('');
  let exhausted = $state(false);
  let busy = $state(false);
  let error = $state('');
  let sent = $state(false);
  const api = $derived(`/api/contests/${encodeURIComponent(slug)}/seb/exit`);

  let destroyed = false;
  let retryTimer: ReturnType<typeof setTimeout> | null = null;

  function clearRetry() {
    if (retryTimer !== null) {
      clearTimeout(retryTimer);
      retryTimer = null;
    }
  }

  async function load(attempt = 1, maxAttempts = MAX_LOAD_ATTEMPTS) {
    clearRetry();
    loading = true;
    exhausted = false;
    try {
      const next = await getJSON<SEBExitInfo>(api);
      if (destroyed) return;
      loadError = '';
      info = next;
      loading = false;
      if (!next.plain) {
        if (attempt < maxAttempts) {
          retryTimer = setTimeout(() => void load(attempt + 1, maxAttempts), RETRY_DELAY_MS);
        } else {
          exhausted = true;
        }
      }
    } catch (err) {
      if (destroyed) return;
      if (attempt < maxAttempts) {
        retryTimer = setTimeout(() => void load(attempt + 1, maxAttempts), RETRY_DELAY_MS);
        return;
      }
      loading = false;
      loadError = errorText(err);
    }
  }

  onMount(() => {
    void load(1);
    return () => {
      destroyed = true;
      clearRetry();
    };
  });

  async function leave(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
    sent = false;
    try {
      const out = await sendJSON<{ quit_url: string }>('POST', api);
      sent = true;
      location.href = out.quit_url;
    } catch (err) {
      error = errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

{#if info?.plain}
  <section class="seb-exit" aria-labelledby="seb-exit-title">
    <h2 id="seb-exit-title">Leave Safe Exam Browser</h2>
    {#if info.secrets_gone}
      <p>This contest is closed. Close Safe Exam Browser from its own menu, or ask room staff.</p>
    {:else}
      <p>Your exam is over. Safe Exam Browser will ask you to confirm before closing.</p>
      <form onsubmit={leave} class="row">
        <button class="btn btn-primary" type="submit" disabled={busy}>Leave Safe Exam Browser</button>
      </form>
      {#if error}<p id="seb-exit-error" class="field-error" role="alert">{error}</p>{/if}
      {#if sent}<p class="muted small">Safe Exam Browser will ask you to confirm.</p>{/if}
    {/if}
  </section>
{:else if loadError}
  <section class="seb-exit" aria-labelledby="seb-exit-title">
    <h2 id="seb-exit-title">Leave Safe Exam Browser</h2>
    <p id="seb-exit-load-error" class="field-error" role="alert">{loadError}</p>
    <div class="row">
      <button class="btn btn-secondary" type="button" disabled={loading} onclick={() => void load(1, 1)}>Try again</button>
    </div>
  </section>
{:else if exhausted}
  <section class="seb-exit" aria-labelledby="seb-exit-title">
    <h2 id="seb-exit-title">Leave Safe Exam Browser</h2>
    <p>The exam is not marked over yet on the server. Try again in a moment, or ask room staff to close Safe Exam Browser.</p>
    <div class="row">
      <button class="btn btn-secondary" type="button" disabled={loading} onclick={() => void load(1, 1)}>Check again</button>
    </div>
  </section>
{/if}

<style>
  .seb-exit {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-5);
    padding-top: var(--space-4);
    border-top: var(--rule) solid var(--line);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-3);
  }
</style>
