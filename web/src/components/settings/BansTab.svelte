<!--
  BansTab: the Bans tab of the Dashboard (v2.2.5, stage F3a), loaded with
  import() the first time it is opened. It lists bans from GET
  /api/admin/bans (active ones by default, a scope filter, a box to find a
  person by email) and is where an admin or owner makes one ("Ban") or ends one
  ("Lift ban"), each with a reason of 10 to 500 characters. A ban takes a scope
  (site, contests, one contest, battles) and an optional end date, typed in
  this browser's time zone and sent as Unix milliseconds. The links on the
  Ratings tab open it with ?scope=battles&ban=email (the Ban dialog filled in)
  or ?email=... (the list narrowed to that person). The server decides who may
  ban whom and shows its refusal in the dialog; this tab only hides what it
  would refuse. Props: `onforbidden` (the person lost the Dashboard).
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import Dialog from '../Dialog.svelte';
  import MonoDigits from '../MonoDigits.svelte';
  import { errorText, getJSON, sendJSON } from '../../lib/api';
  import { formatDateTime } from '../../lib/format';
  import { settingsRefused } from '../../lib/people';
  import { router } from '../../lib/router.svelte';
  import { showToast } from '../../lib/toast.svelte';

  interface Props {
    active?: boolean;
    onforbidden: () => void;
  }
  let { active = true, onforbidden }: Props = $props();

  interface BanRow {
    id: number;
    user_id: number;
    email: string;
    name: string;
    scope: string;
    contest_id: number | null;
    contest_title: string;
    reason: string;
    by_email: string;
    at: number;
    until: number | null;
    lifted_at: number | null;
    lifted_by_email: string;
    lift_reason: string;
    active: boolean;
  }
  interface ContestOption {
    id: number;
    title: string;
  }

  const SCOPES = [
    { id: 'site', label: 'Site' },
    { id: 'contests', label: 'All contests' },
    { id: 'contest', label: 'One contest' },
    { id: 'battles', label: 'Battles' },
  ];
  const scopeLabel = (scope: string) => SCOPES.find((s) => s.id === scope)?.label ?? scope;
  const REASON_ERROR = 'Write a reason of 10 to 500 characters.';

  let bans = $state<BanRow[]>([]);
  let contests = $state<ContestOption[]>([]);
  let loaded = $state(false);
  let loadError = $state('');
  let filterScope = $state(router.query.get('scope') ?? '');
  let showAll = $state(false);
  let find = $state(router.query.get('email') ?? '');
  let busy = $state(false);

  const shown = $derived(
    bans.filter((b) => {
      const q = find.trim().toLowerCase();
      return q === '' || b.email.toLowerCase().includes(q) || b.name.toLowerCase().includes(q);
    }),
  );
  const contestTitle = (b: BanRow) => b.contest_title || contests.find((c) => c.id === b.contest_id)?.title || (b.contest_id === null ? '' : `Contest ${b.contest_id}`);

  function statusOf(b: BanRow): string {
    if (b.lifted_at !== null) return 'Lifted';
    if (!b.active || (b.until !== null && b.until <= Date.now())) return 'Ended';
    return 'Active';
  }

  async function load() {
    const q: string[] = [];
    if (filterScope !== '') q.push(`scope=${encodeURIComponent(filterScope)}`);
    if (!showAll) q.push('active=1');
    try {
      const data = await getJSON<{ bans: BanRow[] }>(`/api/admin/bans${q.length > 0 ? `?${q.join('&')}` : ''}`);
      bans = data.bans ?? [];
      loadError = '';
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) loadError = errorText(err);
    } finally {
      loaded = true;
    }
  }

  async function loadContests() {
    try {
      const data = await getJSON<{ contests: ContestOption[] }>('/api/admin/contests');
      contests = data.contests ?? [];
    } catch {
      // Without titles the list names contests by number and the picker stays empty.
    }
  }

  // The Ban dialog.
  let banOpen = $state(false);
  let email = $state('');
  let scope = $state('site');
  let contestId = $state('');
  let until = $state('');
  let reason = $state('');
  let banError = $state('');
  let emailInput = $state<HTMLInputElement | undefined>();

  function openBan(prefill = '', prefillScope = 'site') {
    email = prefill;
    scope = SCOPES.some((s) => s.id === prefillScope) ? prefillScope : 'site';
    contestId = '';
    until = '';
    reason = '';
    banError = '';
    banOpen = true;
  }

  async function submitBan(event: SubmitEvent) {
    event.preventDefault();
    const who = email.trim();
    const why = reason.trim();
    if (who === '') {
      banError = 'Enter the email address of the person.';
      emailInput?.focus();
      return;
    }
    if (why.length < 10 || why.length > 500) {
      banError = REASON_ERROR;
      return;
    }
    if (scope === 'contest' && contestId === '') {
      banError = 'Choose the contest for a contest ban.';
      return;
    }
    const body: Record<string, unknown> = { email: who, scope, reason: why };
    if (scope === 'contest') body.contest_id = Number(contestId);
    if (until !== '') {
      const end = new Date(until).getTime();
      if (Number.isNaN(end) || end <= Date.now()) {
        banError = 'Choose an end date in the future, or leave it empty.';
        return;
      }
      body.until = end;
    }
    busy = true;
    banError = '';
    try {
      await sendJSON<unknown>('POST', '/api/admin/bans', body);
      banOpen = false;
      showToast(`Banned ${who}`);
      await load();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) banError = errorText(err);
    } finally {
      busy = false;
    }
  }

  // The Lift ban dialog.
  let lifting = $state<BanRow | null>(null);
  let liftReason = $state('');
  let liftError = $state('');

  function openLift(b: BanRow) {
    lifting = b;
    liftReason = '';
    liftError = '';
  }

  async function submitLift(event: SubmitEvent) {
    event.preventDefault();
    const b = lifting;
    if (!b) return;
    const why = liftReason.trim();
    if (why.length < 10 || why.length > 500) {
      liftError = REASON_ERROR;
      return;
    }
    busy = true;
    liftError = '';
    try {
      await sendJSON<unknown>('POST', `/api/admin/bans/${b.id}/lift`, { reason: why });
      lifting = null;
      showToast(`Lifted the ban of ${b.email}`);
      await load();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) liftError = errorText(err);
    } finally {
      busy = false;
    }
  }

  let lastQuery = router.query.toString();

  // Re-apply query parameters when RatingsTab links back to an already-mounted BansTab.
  $effect(() => {
    const q = router.query.toString();
    if (!active || q === lastQuery) return;
    lastQuery = q;
    const nextScope = router.query.get('scope') ?? '';
    const scopeChanged = nextScope !== filterScope;
    filterScope = nextScope;
    find = router.query.get('email') ?? '';
    if (scopeChanged) void load();
    const prefill = router.query.get('ban');
    if (prefill !== null) openBan(prefill, nextScope || 'site');
  });

  onMount(() => {
    void load();
    void loadContests();
    const prefill = router.query.get('ban');
    if (prefill !== null) openBan(prefill, router.query.get('scope') ?? 'site');
  });
</script>

<section class="section" aria-labelledby="bans-heading">
  <div class="head">
    <h2 id="bans-heading" tabindex="-1">Bans</h2>
    <button type="button" class="btn btn-primary" onclick={() => openBan()}>Ban</button>
  </div>
  <p class="muted">A ban keeps a person out of the site, of every contest, of one contest or of battles. The reason stays with staff and is never shown to the person.</p>

  <div class="filters">
    <div class="field">
      <label for="bans-scope">Scope</label>
      <select id="bans-scope" class="select" bind:value={filterScope} onchange={() => void load()}>
        <option value="">Every scope</option>
        {#each SCOPES as s (s.id)}<option value={s.id}>{s.label}</option>{/each}
      </select>
    </div>
    <div class="field find">
      <label for="bans-find">Find a person</label>
      <input id="bans-find" class="input" type="search" autocomplete="off" spellcheck="false" bind:value={find} />
    </div>
    <label class="choice"><input type="checkbox" bind:checked={showAll} onchange={() => void load()} /> Show lifted and ended bans</label>
  </div>

  {#if loadError !== ''}
    <p class="field-error" role="alert">{loadError}</p>
    <button type="button" class="btn btn-secondary" onclick={() => void load()}>Try again</button>
  {:else if !loaded}
    <p class="muted" role="status">Loading bans.</p>
  {:else if shown.length === 0}
    <p class="muted">No bans match.</p>
  {:else}
    <div class="table-wrap list">
      <table class="table table-stack bans">
        <thead>
          <tr>
            <th scope="col">Person</th>
            <th scope="col">Scope</th>
            <th scope="col">Reason</th>
            <th scope="col">Made</th>
            <th scope="col">Ends</th>
            <th scope="col">Status</th>
            <th scope="col"><span class="visually-hidden">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each shown as b (b.id)}
            <tr data-focus-row={b.id}>
              <th scope="row" class="person">{b.email}{#if b.name !== ''}<span class="muted note">{b.name}</span>{/if}</th>
              <td class="cell"><span class="cell-label">Scope</span>{scopeLabel(b.scope)}{#if b.contest_id !== null}<span class="muted note">{contestTitle(b)}</span>{/if}</td>
              <td class="cell"><span class="cell-label">Reason</span>{b.reason}{#if b.lift_reason !== ''}<span class="muted note">Lifted{#if b.lifted_by_email !== ''} by {b.lifted_by_email}{/if}: {b.lift_reason}</span>{/if}</td>
              <td class="cell"><span class="cell-label">Made</span><MonoDigits text={formatDateTime(b.at)} />{#if b.by_email !== ''}<span class="muted note">{b.by_email}</span>{/if}</td>
              <td class="cell"><span class="cell-label">Ends</span>{#if b.until !== null}<MonoDigits text={formatDateTime(b.until)} />{:else}<span class="muted">No end date</span>{/if}</td>
              <td class="cell"><span class="cell-label">Status</span>{statusOf(b)}</td>
              <td class="cell actions">
                {#if statusOf(b) === 'Active'}
                  <button type="button" class="btn btn-quiet btn-compact" aria-label="Lift ban of {b.email}" onclick={() => openLift(b)}>Lift ban</button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}

  <Dialog open={banOpen} onclose={() => (banOpen = false)} title="Ban a person" kind="small" {busy} initialFocus={() => emailInput}>
    <form class="reason-form" novalidate onsubmit={submitBan}>
      <div class="field">
        <label for="ban-email">Email address</label>
        <input id="ban-email" class="input" type="email" autocomplete="off" spellcheck="false" bind:value={email} bind:this={emailInput} />
      </div>
      <div class="field">
        <label for="ban-scope">Scope</label>
        <select id="ban-scope" class="select" bind:value={scope}>
          {#each SCOPES as s (s.id)}<option value={s.id}>{s.label}</option>{/each}
        </select>
      </div>
      {#if scope === 'contest'}
        <div class="field">
          <label for="ban-contest">Contest</label>
          <select id="ban-contest" class="select" bind:value={contestId}>
            <option value="">Choose a contest</option>
            {#each contests as c (c.id)}<option value={String(c.id)}>{c.title}</option>{/each}
          </select>
        </div>
      {/if}
      <div class="field">
        <label for="ban-until">Ends on (optional)</label>
        <input id="ban-until" class="input" type="datetime-local" bind:value={until} />
        <p class="muted hint">In this browser's time zone. Leave it empty for a ban that lasts until someone lifts it.</p>
      </div>
      <div class="field">
        <label for="ban-reason">Reason</label>
        <textarea id="ban-reason" class="input" rows="3" maxlength="500" bind:value={reason} aria-required="true"></textarea>
      </div>
      {#if banError !== ''}<p class="field-error" role="alert">{banError}</p>{/if}
      <div class="form-actions">
        <button type="submit" class="btn btn-primary" disabled={busy}>Ban</button>
        <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => (banOpen = false)}>Cancel</button>
      </div>
    </form>
  </Dialog>

  <Dialog open={lifting !== null} onclose={() => (lifting = null)} title={lifting ? `Lift ban of ${lifting.email}` : 'Lift ban'} kind="small" {busy}>
    {#if lifting}
      <form class="reason-form" novalidate onsubmit={submitLift}>
        <p class="muted">
          {#if lifting.scope === 'site'}
            The site ban ends now and the person can sign in and use the site again.
          {:else if lifting.scope === 'contests'}
            The contests ban ends now and the person can enter contests again.
          {:else if lifting.scope === 'contest'}
            The contest ban ends now and the person can enter this contest again.
          {:else if lifting.scope === 'battles'}
            The battles ban ends now and the person can join battles again.
          {:else}
            The {scopeLabel(lifting.scope).toLowerCase()} ban ends now.
          {/if}
        </p>
        <div class="field">
          <label for="lift-reason">Reason</label>
          <textarea id="lift-reason" class="input" rows="3" maxlength="500" bind:value={liftReason} aria-required="true"></textarea>
        </div>
        {#if liftError !== ''}<p class="field-error" role="alert">{liftError}</p>{/if}
        <div class="form-actions">
          <button type="submit" class="btn btn-primary" disabled={busy}>Lift ban</button>
          <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => (lifting = null)}>Cancel</button>
        </div>
      </form>
    {/if}
  </Dialog>
</section>

<style>
  .head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
  }

  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-3);
    margin-top: var(--space-4);
  }

  .find {
    flex: 1 1 14rem;
    max-width: 24rem;
  }

  .choice {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .list {
    margin-top: var(--space-3);
  }

  .person {
    font-weight: 500;
    overflow-wrap: anywhere;
  }

  .note {
    display: block;
    font-size: var(--fs-0);
  }

  .actions {
    text-align: right;
  }

  .cell-label {
    display: none;
  }

  .hint {
    font-size: var(--fs-0);
  }

  .reason-form {
    display: grid;
    gap: var(--space-3);
  }

  .form-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }

  @media (width < 768px) {
    .bans tbody tr {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      align-items: start;
    }

    .person,
    .actions {
      grid-column: 1 / -1;
    }

    .actions {
      text-align: left;
    }

    .cell-label {
      display: inline;
      margin-inline-end: var(--space-1);
      color: var(--ink-muted);
    }
  }
</style>
