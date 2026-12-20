<!--
  SEBExitPanel: how a student leaves Safe Exam Browser (v3.0.0 stage D). It
  shows inside Safe Exam Browser only. After submit, time up or the end of the
  contest it offers a plain exit. Mid-exam it asks for the exit PIN that room
  staff read out. A right PIN returns the quit address and the page sends
  Safe Exam Browser there, where its own prompt appears. The page cannot see
  whether the student confirms, so the copy says "ask room staff" rather than
  "you have left" (V300-43). Props: slug, the contest's slug.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import { errorText, getJSON, sendJSON } from '../lib/api';
  import type { SEBExitInfo } from '../lib/seb';

  let { slug }: { slug: string } = $props();

  let info = $state<SEBExitInfo | null>(null);
  let pin = $state('');
  let busy = $state(false);
  let error = $state('');
  let sent = $state(false);
  const api = $derived(`/api/contests/${encodeURIComponent(slug)}/seb/exit`);

  onMount(async () => {
    try {
      info = await getJSON<SEBExitInfo>(api);
    } catch {
      // Without the state the box still asks for a PIN, and the server decides.
    }
  });

  async function leave(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
    try {
      const out = await sendJSON<{ quit_url: string }>('POST', api, { pin: pin.trim() });
      pin = '';
      sent = true;
      location.href = out.quit_url;
    } catch (err) {
      error = errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<section class="seb-exit" aria-labelledby="seb-exit-title">
  <h2 id="seb-exit-title">Leave Safe Exam Browser</h2>
  {#if info?.secrets_gone}
    <p>This contest is closed. Close Safe Exam Browser from its own menu, or ask room staff.</p>
  {:else if info?.plain}
    <p>The exam is over, so you do not need a PIN.</p>
  {:else}
    <p>Ask room staff for your exit PIN. They give a new one each time.</p>
  {/if}
  <form onsubmit={leave} class="row">
    {#if !info?.plain}
      <label class="field" for="seb-exit-pin">
        Exit PIN
        <input
          id="seb-exit-pin"
          class="input mono"
          type="text"
          inputmode="text"
          autocomplete="off"
          autocapitalize="characters"
          spellcheck="false"
          maxlength="12"
          bind:value={pin}
          aria-describedby={error ? 'seb-exit-error' : undefined}
        />
      </label>
    {/if}
    <button class="btn btn-primary" type="submit" disabled={busy || sent || (!info?.plain && pin.trim() === '')}>Leave Safe Exam Browser</button>
  </form>
  {#if error}<p id="seb-exit-error" class="field-error" role="alert">{error}</p>{/if}
  {#if sent}<p class="muted small">Safe Exam Browser will ask you to confirm. If you cancel, your PIN still works.</p>{/if}
</section>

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

  .field {
    display: grid;
    gap: var(--space-1);
    max-width: var(--measure-narrow);
  }
</style>
