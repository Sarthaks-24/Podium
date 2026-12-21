<!--
  SEBExitPanel: plain exit from Safe Exam Browser once the student's exam is
  over (submit, time up or contest end; V300-90, V300-91). Renders inside Safe
  Exam Browser only, and renders nothing while the exam is still running.
  Choosing "Leave Safe Exam Browser" fetches the contest's quit URL and sends
  Safe Exam Browser there, where SEB shows its own confirmation prompt.
  Props: slug, the contest's slug.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import { errorText, getJSON, sendJSON } from '../lib/api';
  import type { SEBExitInfo } from '../lib/seb';

  let { slug }: { slug: string } = $props();

  let info = $state<SEBExitInfo | null>(null);
  let busy = $state(false);
  let error = $state('');
  let sent = $state(false);
  const api = $derived(`/api/contests/${encodeURIComponent(slug)}/seb/exit`);

  onMount(async () => {
    try {
      info = await getJSON<SEBExitInfo>(api);
    } catch {
      // Leave the panel hidden if the exit state cannot be read.
    }
  });

  async function leave(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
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
        <button class="btn btn-primary" type="submit" disabled={busy || sent}>Leave Safe Exam Browser</button>
      </form>
      {#if error}<p id="seb-exit-error" class="field-error" role="alert">{error}</p>{/if}
      {#if sent}<p class="muted small">Safe Exam Browser will ask you to confirm.</p>{/if}
    {/if}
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
