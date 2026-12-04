<!--
  BanStudentDialog: bans one student from this contest, for an organiser of
  it, with POST /api/admin/bans (scope contest). The student, an optional
  end typed in this browser's time zone, and a reason of 10 to 500
  characters that staff read and the student never sees. A refusal shows
  inside the dialog. Lifting a ban is in the Bans tab of the Dashboard.

  Props: `open`, `contestId`, `students` ({ user_id, name, email }),
  `onclose` and `ondone(message)`, given the sentence the page shows as a toast.
-->
<script lang="ts">
  import Dialog from '../Dialog.svelte';
  import { ApiError, errorText, sendJSON } from '../../lib/api';

  interface Props {
    open: boolean;
    contestId: number;
    students: readonly { user_id: number; name: string; email?: string }[];
    onclose: () => void;
    ondone: (message: string) => Promise<void> | void;
  }

  let { open, contestId, students, onclose, ondone }: Props = $props();

  let user = $state('');
  let until = $state('');
  let reason = $state('');
  let error = $state('');
  let busy = $state(false);

  $effect(() => {
    if (open) {
      user = '';
      until = '';
      reason = '';
      error = '';
    }
  });

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    const who = students.find((s) => String(s.user_id) === user);
    const why = reason.trim();
    if (!who?.email) {
      error = 'Choose a student.';
      return;
    }
    if (why.length < 10 || why.length > 500) {
      error = 'Write a reason of 10 to 500 characters.';
      return;
    }
    const body: Record<string, unknown> = { email: who.email, scope: 'contest', contest_id: contestId, reason: why };
    if (until !== '') {
      const end = new Date(until).getTime();
      if (Number.isNaN(end) || end <= Date.now()) {
        error = 'Choose an end date in the future, or leave it empty.';
        return;
      }
      body.until = end;
    }
    busy = true;
    error = '';
    try {
      await sendJSON<unknown>('POST', '/api/admin/bans', body);
      user = '';
      until = '';
      reason = '';
      await ondone(`Banned ${who.name} from this contest`);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return;
      error = errorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog {open} {onclose} {busy} title="Ban a student from this contest" closeLabel="Close">
  <form class="form" novalidate onsubmit={submit}>
    <div class="field">
      <label for="cban-user">Student</label>
      <select id="cban-user" aria-required="true" class="select" bind:value={user}>
        <option value="">Choose a student</option>
        {#each students as s (s.user_id)}<option value={String(s.user_id)}>{s.name}</option>{/each}
      </select>
    </div>
    <div class="field">
      <label for="cban-until">Ends on (optional)</label>
      <input id="cban-until" class="input" type="datetime-local" bind:value={until} />
      <p class="field-help">In this browser's time zone. Leave it empty for a ban that lasts until you lift it.</p>
    </div>
    <div class="field">
      <label for="cban-reason">Reason</label>
      <textarea id="cban-reason" class="input" rows="3" maxlength="500" aria-required="true" aria-describedby="cban-reason-help" bind:value={reason}></textarea>
      <p id="cban-reason-help" class="field-help">Staff read this. The student is not shown it.</p>
    </div>
    {#if error}<p class="field-error" role="alert">{error}</p>{/if}
    <div class="actions">
      <button type="submit" class="btn btn-primary" disabled={busy}>Ban</button>
      <button type="button" class="btn btn-secondary" disabled={busy} onclick={onclose}>Cancel</button>
    </div>
  </form>
</Dialog>

<style>
  .form {
    display: grid;
    gap: var(--space-4);
    margin-top: var(--space-3);
  }

  .actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
    margin-top: var(--space-2);
  }
</style>
