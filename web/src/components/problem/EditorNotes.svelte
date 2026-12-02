<!--
  EditorNotes: the problem editor's notes above the tabs (split out of
  ProblemEditor to keep it readable): that the problem is archived; that a
  live contest uses it, with a link to each one's live view (where "Update
  students now" gives students the saved change) and the "Reason for this
  change" field a save then needs; and that the AI assistant wrote the
  draft. Props: `problem`, `aiDraft`, `reason` (bindable) and `fields`
  (the save's field errors, for `reason`).
-->
<script lang="ts">
  import Dialog from '../Dialog.svelte';
  import { errorText } from '../../lib/api';
  import { formatDateTime } from '../../lib/format';
  import type { Problem } from '../../lib/problems';
  import { withdrawAcceptance } from '../../lib/contestAdd';

  type Acceptance = { by_email: string; at: number; reason: string; live: boolean };
  type EditorProblem = Problem & { acceptance?: Acceptance };

  interface Props {
    problem: EditorProblem;
    aiDraft: boolean;
    canWithdraw: boolean;
    reason: string;
    fields: Record<string, string>;
  }

  let { problem, aiDraft, canWithdraw, reason = $bindable(), fields }: Props = $props();
  let acceptance = $derived<Acceptance | null>(problem.acceptance?.at ? problem.acceptance : null);
  let withdrawOpen = $state(false);
  let withdrawBusy = $state(false);
  let withdrawReason = $state('');
  let withdrawError = $state('');

  function openWithdraw() {
    if (!canWithdraw) return;
    withdrawReason = '';
    withdrawError = '';
    withdrawOpen = true;
  }

  async function runWithdraw(event: SubmitEvent) {
    event.preventDefault();
    if (!canWithdraw) return;
    const reasonText = withdrawReason.trim();
    if (reasonText.length < 10) {
      withdrawError = 'Enter a reason with at least 10 characters.';
      return;
    }
    withdrawBusy = true;
    withdrawError = '';
    try {
      await withdrawAcceptance(problem.id, reasonText);
      if (acceptance) acceptance = { ...acceptance, live: false };
      withdrawOpen = false;
    } catch (err) {
      withdrawError = errorText(err);
    } finally {
      withdrawBusy = false;
    }
  }
</script>

{#if problem.archived}
  <div class="banner banner-info lead">
    <p>This problem is archived. It is hidden from the bank and kept for the contests that used it. Choose Restore in the menu to bring it back.</p>
  </div>
{/if}

{#if (problem.live_contests ?? []).length > 0}
  {@const live = problem.live_contests ?? []}
  <div class="banner banner-info lead live-note">
    <p>
      {live.map((c) => c.title).join(', ')}
      {live.length === 1 ? 'is' : 'are'} live with this problem. Students keep seeing it as it was until you choose Update
      students now on the contest's live view.
    </p>
    <ul class="consoles">
      {#each live as c (c.contest_id)}
        <li><a href="/admin/contests/{c.contest_id}/console#versions-title">Open the live view of {c.title}</a> (problem {c.label})</li>
      {/each}
    </ul>
    <div class="field reason-field">
      <label for="reason">Reason for this change</label>
      <input
        id="reason"
        class="input"
        type="text"
        maxlength="500"
        autocomplete="off"
        bind:value={reason}
        aria-invalid={fields.reason ? 'true' : undefined}
        aria-describedby="reason-help{fields.reason ? ' reason-error' : ''}"
      />
      <p id="reason-help" class="field-help">Required while a contest is live. It is kept in the contest's history of changes.</p>
      {#if fields.reason}<p id="reason-error" class="field-error">{fields.reason}</p>{/if}
    </div>
  </div>
{/if}

{#if aiDraft}
  <div class="banner banner-info lead">
    <p>
      The AI assistant wrote this draft. Read the statement, the solutions and the tests before you use it. Students see it only after it is validated and either reviewed or accepted without review, in a contest or in battles. The AI draft tag goes when you change and save the statement or a solution.
    </p>
  </div>
{/if}

{#if acceptance}
  <div class="banner banner-info lead acceptance-note">
    <p>Accepted without review by {acceptance.by_email} on <time datetime={new Date(acceptance.at).toISOString()}>{formatDateTime(acceptance.at)}</time>.</p>
    <p>Reason: {acceptance.reason}</p>
    {#if acceptance.live}
      {#if canWithdraw}<button type="button" class="btn btn-secondary" onclick={openWithdraw}>Withdraw acceptance</button>{/if}
    {:else}
      <p>This acceptance is no longer active.</p>
    {/if}
  </div>
{/if}

{#if canWithdraw}
  <Dialog open={withdrawOpen} onclose={() => (withdrawOpen = false)} labelledby="withdraw-title" busy={withdrawBusy} kind="small">
    <h2 id="withdraw-title">Withdraw acceptance</h2>
    <form class="form" novalidate onsubmit={runWithdraw}>
      <div class="field">
        <label for="withdraw-reason">Reason</label>
        <textarea id="withdraw-reason" class="input" rows="4" maxlength="500" bind:value={withdrawReason} aria-invalid={withdrawError ? 'true' : undefined} aria-describedby={withdrawError ? 'withdraw-error' : undefined}></textarea>
      </div>
      {#if withdrawError}<p id="withdraw-error" class="field-error" role="alert">{withdrawError}</p>{/if}
      <div class="create-actions">
        <button type="submit" class="btn btn-primary" disabled={withdrawBusy}>Withdraw acceptance</button>
        <button type="button" class="btn btn-quiet" disabled={withdrawBusy} onclick={() => (withdrawOpen = false)}>Cancel</button>
      </div>
    </form>
  </Dialog>
{/if}

<style>
  .reason-field {
    max-width: var(--measure-form);
    margin-top: var(--space-3);
  }

  .consoles {
    margin: var(--space-2) 0 0;
    padding-left: var(--space-5);
  }

  .lead {
    margin-top: var(--space-4);
    max-width: var(--measure-form);
  }

  .acceptance-note {
    margin-bottom: var(--space-3);
  }
</style>
