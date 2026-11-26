<!--
  RatingsTab: the Ratings tab of the Dashboard (v2.2.0, stage K), loaded with
  import() the first time it is opened. It is where staff run battles and
  contest points for students:
  - Settings: the battles and points leaderboard switches (admins and
    owners), and the battle settings (on, players per room, allowed during
    contests) and the points switch, which only owners change; an admin
    sees their current values and no controls.
  - Students: every student with real name, email, battle name, rating,
    battles, streak, contest points, graded contests and last activity,
    merged from GET /api/admin/battles/players and /api/admin/points/players,
    searched by real name, email or battle name, 50 a page. Per student:
    Reset name, Block or Unblock (with a reason), and for owners Edit rating
    and Set points (each with a reason).
  - Battles: every battle, newest first, 25 a page, a View of an ended one
    (real names with battle names beside them) and End battle for a running
    one.
  Staff always see the real name beside a battle name. The rules are the
  server's; this hides what it would refuse. Props: `owner` (the viewer is an
  owner) and `onforbidden` (the person lost the Dashboard).
-->
<script lang="ts">
  import { tick } from 'svelte';
  import ConfirmDialog from '../ConfirmDialog.svelte';
  import Dialog from '../Dialog.svelte';
  import MonoDigits from '../MonoDigits.svelte';
  import { errorText, getJSON, sendJSON } from '../../lib/api';
  import { countOf, formatDateTime } from '../../lib/format';
  import { pageOf } from '../../lib/paging';
  import { settingsRefused } from '../../lib/people';
  import {
    clockText,
    endedByText,
    mergePlayers,
    searchRows,
    unratedText,
    type BattlePlayer,
    type BattleResults,
    type BattleRow,
    type PointsPlayer,
    type RatingRow,
  } from '../../lib/ratings';
  import { showToast } from '../../lib/toast.svelte';

  interface Props {
    owner: boolean;
    onforbidden: () => void;
  }

  let { owner, onforbidden }: Props = $props();

  interface BattleSettings {
    on: boolean;
    players_max: number;
    during_contest: boolean;
    leaderboard_shown: boolean;
  }
  interface PointsSettings {
    points_on: boolean;
    leaderboard_shown: boolean;
  }

  const PAGE_SIZE = 50;

  let status = $state<'loading' | 'ready' | 'error'>('loading');
  let loadError = $state('');
  let battleSettings = $state<BattleSettings>({ on: false, players_max: 15, during_contest: true, leaderboard_shown: false });
  let pointsSettings = $state<PointsSettings>({ points_on: false, leaderboard_shown: false });
  let rows = $state<RatingRow[]>([]);
  let battleRows = $state<BattleRow[]>([]);
  let battlePage = $state(1);
  let battleTotal = $state(0);
  let battlePer = $state(25);
  let filter = $state('');
  let studentPage = $state(1);

  // The owner's settings form, copied from the server's values after each load.
  let formOn = $state(false);
  let formMax = $state('15');
  let formDuring = $state(true);
  let formPoints = $state(false);
  let settingsError = $state('');
  let savingBattles = $state(false);
  let savingPoints = $state(false);

  const shown = $derived(searchRows(rows, filter));
  const view = $derived(pageOf(shown, studentPage, PAGE_SIZE));
  const battlePages = $derived(Math.max(1, Math.ceil(battleTotal / battlePer)));

  function adopt() {
    formOn = battleSettings.on;
    formMax = String(battleSettings.players_max);
    formDuring = battleSettings.during_contest;
    formPoints = pointsSettings.points_on;
  }

  async function loadStudents() {
    const battles = await getJSON<{ players: BattlePlayer[] }>('/api/admin/battles/players');
    let points: PointsPlayer[] | null = null;
    if (pointsSettings.points_on) {
      try {
        points = (await getJSON<{ players: PointsPlayer[] }>('/api/admin/points/players')).players ?? [];
      } catch {
        // Points answer 404 the moment they are switched off; the columns then read Off.
        points = null;
      }
    }
    rows = mergePlayers(battles.players ?? [], points);
  }

  async function loadBattles(page = battlePage) {
    const data = await getJSON<{ total: number; page: number; per: number; rows: BattleRow[] }>(`/api/admin/battles?page=${page}`);
    battleRows = data.rows ?? [];
    battleTotal = data.total;
    battlePage = data.page;
    battlePer = data.per || 25;
  }

  async function loadAll() {
    status = 'loading';
    try {
      battleSettings = await getJSON<BattleSettings>('/api/admin/battles/settings');
      pointsSettings = await getJSON<PointsSettings>('/api/admin/points/settings');
      adopt();
      await Promise.all([loadStudents(), loadBattles(1)]);
      status = 'ready';
    } catch (err) {
      if (settingsRefused(err, onforbidden)) return;
      loadError = errorText(err);
      status = 'error';
    }
  }

  $effect(() => {
    void loadAll();
  });

  /** Reads the lists again after a change; a failure shows as a toast. */
  async function refresh() {
    try {
      await Promise.all([loadStudents(), loadBattles()]);
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
    }
  }

  async function saveBattleSettings(event: SubmitEvent) {
    event.preventDefault();
    settingsError = '';
    const max = Number(formMax);
    if (formMax.trim() === '' || !Number.isInteger(max) || max < 2 || max > 15) {
      settingsError = 'Players per room must be a whole number from 2 to 15.';
      document.getElementById('ratings-max')?.focus();
      return;
    }
    savingBattles = true;
    try {
      battleSettings = await sendJSON<BattleSettings>('PUT', '/api/admin/battles/settings', { on: formOn, players_max: max, during_contest: formDuring });
      adopt();
      showToast('Saved the battle settings');
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) settingsError = errorText(err);
    } finally {
      savingBattles = false;
    }
  }

  async function savePointsSettings(event: SubmitEvent) {
    event.preventDefault();
    savingPoints = true;
    try {
      pointsSettings = await sendJSON<PointsSettings>('PUT', '/api/admin/points/settings', { points_on: formPoints });
      adopt();
      showToast('Saved the points setting');
      await refresh();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
    } finally {
      savingPoints = false;
    }
  }

  let switching = $state('');

  /** The two leaderboard switches take effect at once. */
  async function switchBoard(kind: 'battles' | 'points', shownNow: boolean) {
    switching = kind;
    try {
      const data = await sendJSON<{ shown: boolean }>('PUT', `/api/admin/${kind}/leaderboard`, { shown: shownNow });
      if (kind === 'battles') battleSettings.leaderboard_shown = data.shown;
      else pointsSettings.leaderboard_shown = data.shown;
      showToast(`${kind === 'battles' ? 'Battle' : 'Points'} leaderboard is ${data.shown ? 'shown' : 'hidden'}`);
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
      // Put the box back to what the server holds.
      if (kind === 'battles') battleSettings.leaderboard_shown = !shownNow;
      else pointsSettings.leaderboard_shown = !shownNow;
    } finally {
      switching = '';
    }
  }

  // Actions on one student or battle.
  type Form = { kind: 'block' | 'rating' | 'points'; row: RatingRow } | null;
  type Ask = { kind: 'unblock' | 'reset' | 'end'; row?: RatingRow; battle?: BattleRow } | null;
  let form = $state<Form>(null);
  let ask = $state<Ask>(null);
  let value = $state('');
  let reason = $state('');
  let formError = $state('');
  let busy = $state(false);
  let valueInput = $state<HTMLInputElement | undefined>();
  let reasonInput = $state<HTMLInputElement | undefined>();

  function openForm(kind: 'block' | 'rating' | 'points', row: RatingRow) {
    form = { kind, row };
    value = kind === 'rating' ? String(row.rating) : kind === 'points' ? String(row.points?.total ?? 0) : '';
    reason = '';
    formError = '';
  }

  const formCopy = $derived.by(() => {
    if (form?.kind === 'block') return { title: `Block ${form.row.name} from battles`, label: 'Block' };
    if (form?.kind === 'rating') return { title: `Edit rating for ${form.row.name}`, label: 'Edit rating' };
    if (form?.kind === 'points') return { title: `Set contest points for ${form.row.name}`, label: 'Set points' };
    return { title: '', label: '' };
  });

  async function submitForm(event: SubmitEvent) {
    event.preventDefault();
    const f = form;
    if (!f) return;
    formError = '';
    const why = reason.trim();
    let n = 0;
    if (f.kind !== 'block') {
      n = Number(value);
      const bad = value.trim() === '' || !Number.isInteger(n);
      if (f.kind === 'rating' && (bad || n < -5000 || n > 5000)) {
        formError = 'Enter the rating as a whole number from -5000 to 5000.';
      } else if (f.kind === 'points' && (bad || n < 0)) {
        formError = "Enter the total as a whole number, 0 or more. A total can't be below 0.";
      }
      if (formError !== '') {
        valueInput?.focus();
        return;
      }
    }
    if (why === '') {
      formError = 'Write the reason for the change.';
      reasonInput?.focus();
      return;
    }
    busy = true;
    try {
      if (f.kind === 'block') {
        await sendJSON<unknown>('PUT', `/api/admin/battles/blocks/${f.row.user_id}`, { reason: why });
        showToast(`Blocked ${f.row.name} from battles`);
      } else if (f.kind === 'rating') {
        await sendJSON<unknown>('PUT', `/api/admin/battles/ratings/${f.row.user_id}`, { rating: n, reason: why });
        showToast(`Set the rating of ${f.row.name} to ${n}`);
      } else {
        await sendJSON<unknown>('PUT', `/api/admin/points/${f.row.user_id}`, { total: n, reason: why });
        showToast(`Set the contest points of ${f.row.name} to ${n}`);
      }
      form = null;
      await refresh();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) formError = errorText(err);
    } finally {
      busy = false;
    }
  }

  const askCopy = $derived.by(() => {
    if (ask?.kind === 'unblock' && ask.row) return { title: `Unblock ${ask.row.name}?`, body: 'They can create and join battles again.', label: 'Unblock', danger: false };
    if (ask?.kind === 'reset' && ask.row)
      return { title: `Reset the battle name of ${ask.row.name}?`, body: 'The name is replaced by the default name. They can choose another.', label: 'Reset name', danger: true };
    if (ask?.kind === 'end' && ask.battle)
      return { title: `End battle ${ask.battle.code}?`, body: 'It stops for every player now and is not rated.', label: 'End battle', danger: true };
    return { title: '', body: '', label: 'Confirm', danger: false };
  });

  async function confirmAsk() {
    const a = ask;
    if (!a) return;
    busy = true;
    try {
      if (a.kind === 'unblock' && a.row) {
        await sendJSON<unknown>('DELETE', `/api/admin/battles/blocks/${a.row.user_id}`);
        showToast(`Unblocked ${a.row.name}`);
      } else if (a.kind === 'reset' && a.row) {
        await sendJSON<unknown>('POST', `/api/admin/battles/names/${a.row.user_id}/reset`);
        showToast(`Reset the battle name of ${a.row.name}`);
      } else if (a.kind === 'end' && a.battle) {
        await sendJSON<unknown>('POST', `/api/admin/battles/${a.battle.id}/end`);
        showToast(`Ended battle ${a.battle.code}`);
      }
      await refresh();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
    } finally {
      busy = false;
      ask = null;
    }
  }

  // The battle being read.
  let opened = $state<BattleResults | null>(null);
  let openedError = $state('');
  let openedHeading = $state<HTMLHeadingElement | undefined>();
  let openedFrom: HTMLElement | null = null;

  async function openBattle(b: BattleRow) {
    openedFrom = document.activeElement as HTMLElement | null;
    openedError = '';
    try {
      opened = await getJSON<BattleResults>(`/api/admin/battles/${b.id}`);
      await tick();
      openedHeading?.focus();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) openedError = errorText(err);
    }
  }

  function closeBattle() {
    opened = null;
    openedError = '';
    openedFrom?.focus();
    openedFrom = null;
  }

  /** After a page turn, focus stays on the button used, or moves to the other one, or to the heading. */
  async function settleFocus(prefix: string, step: -1 | 1, headingId: string) {
    await tick();
    const used = document.getElementById(`${prefix}-${step < 0 ? 'prev' : 'next'}`) as HTMLButtonElement | null;
    if (used && !used.disabled) return;
    const other = document.getElementById(`${prefix}-${step < 0 ? 'next' : 'prev'}`) as HTMLButtonElement | null;
    if (other && !other.disabled) other.focus();
    else document.getElementById(headingId)?.focus();
  }

  async function turnStudents(step: -1 | 1) {
    studentPage = Math.min(Math.max(1, view.page + step), view.pages);
    await settleFocus('ratings', step, 'ratings-students');
  }

  async function turnBattles(step: -1 | 1) {
    try {
      await loadBattles(Math.min(Math.max(1, battlePage + step), battlePages));
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
      return;
    }
    await settleFocus('battles', step, 'ratings-battles');
  }

  const STATES: Record<string, string> = { waiting: 'Waiting', running: 'Running', ended: 'Ended', closed: 'Closed' };
  const onOff = (v: boolean) => (v ? 'On' : 'Off');
</script>

{#if status === 'loading'}
  <p class="muted" role="status">Loading ratings.</p>
{:else if status === 'error'}
  <div class="section">
    <p class="field-error" role="alert">{loadError} Check your connection, then try again.</p>
    <button type="button" class="btn btn-secondary" onclick={() => void loadAll()}>Try again</button>
  </div>
{:else}
  <section class="section" aria-labelledby="ratings-settings">
    <h2 id="ratings-settings">Battles and points</h2>
    <p class="intro muted">
      Battles are live rooms where students solve problems against each other and earn a rating. Contest points come from graded contests.
      {#if !owner}Only an owner changes the settings below.{/if}
    </p>

    <h3 class="sub">Leaderboards</h3>
    <div class="switches">
      <label class="choice">
        <input type="checkbox" checked={battleSettings.leaderboard_shown} disabled={switching !== ''} onchange={(e) => void switchBoard('battles', e.currentTarget.checked)} />
        Show the battle leaderboard to students
      </label>
      {#if pointsSettings.points_on}
        <label class="choice">
          <input type="checkbox" checked={pointsSettings.leaderboard_shown} disabled={switching !== ''} onchange={(e) => void switchBoard('points', e.currentTarget.checked)} />
          Show the points leaderboard to students
        </label>
      {/if}
    </div>

    <h3 class="sub">Battle settings</h3>
    {#if owner}
      <form class="settings" novalidate onsubmit={saveBattleSettings}>
        <label class="choice"><input type="checkbox" bind:checked={formOn} /> Battles are on</label>
        <label class="choice"><input type="checkbox" bind:checked={formDuring} /> Allow battles while a contest is running</label>
        <div class="field max">
          <label for="ratings-max">Players per room</label>
          <input
            id="ratings-max"
            class="input"
            type="text"
            inputmode="numeric"
            autocomplete="off"
            bind:value={formMax}
            aria-invalid={settingsError !== '' ? 'true' : undefined}
            aria-describedby={settingsError !== '' ? 'ratings-max-error' : 'ratings-max-help'}
          />
          <p id="ratings-max-help" class="field-help">A whole number from 2 to 15.</p>
        </div>
        {#if settingsError !== ''}<p id="ratings-max-error" class="field-error" role="alert">{settingsError}</p>{/if}
        <button type="submit" class="btn btn-secondary" disabled={savingBattles}>Save battle settings</button>
      </form>
    {:else}
      <dl class="values">
        <div><dt>Battles</dt><dd>{onOff(battleSettings.on)}</dd></div>
        <div><dt>Players per room</dt><dd><MonoDigits text={String(battleSettings.players_max)} /></dd></div>
        <div><dt>While a contest is running</dt><dd>{battleSettings.during_contest ? 'Allowed' : 'Not allowed'}</dd></div>
      </dl>
    {/if}

    <h3 class="sub">Contest points</h3>
    {#if owner}
      <form class="settings" novalidate onsubmit={savePointsSettings}>
        <label class="choice"><input type="checkbox" bind:checked={formPoints} /> Contest points are on</label>
        <button type="submit" class="btn btn-secondary" disabled={savingPoints}>Save points setting</button>
      </form>
    {:else}
      <dl class="values">
        <div><dt>Contest points</dt><dd>{onOff(pointsSettings.points_on)}</dd></div>
      </dl>
    {/if}
  </section>

  <section class="section" aria-labelledby="ratings-students">
    <h2 id="ratings-students" tabindex="-1">Students</h2>
    <p class="intro muted">
      Real names, with the battle name each student chose.
      {#if !pointsSettings.points_on}Contest points are off, so those columns read Off.{/if}
    </p>
    <div class="filters">
      <div class="field filter">
        <label for="ratings-filter">Find a student</label>
        <input id="ratings-filter" class="input" type="search" autocomplete="off" spellcheck="false" bind:value={filter} oninput={() => (studentPage = 1)} />
      </div>
    </div>
    <div class="table-wrap list">
      <table class="table table-stack ratings">
        <thead>
          <tr>
            <th scope="col">Student</th>
            <th scope="col">Battle name</th>
            <th scope="col">Rating</th>
            <th scope="col">Battles</th>
            <th scope="col">Streak</th>
            <th scope="col">Contest points</th>
            <th scope="col">Graded contests</th>
            <th scope="col">Last activity</th>
            <th scope="col"><span class="visually-hidden">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each view.rows as row (row.user_id)}
            <tr>
              <th scope="row" class="student">
                <span class="real">{row.name}</span>
                <span class="email muted">{row.email}</span>
                {#if row.blocked}<span class="blocked">Blocked from battles</span>{/if}
              </th>
              <td class="cell"><span class="cell-label">Battle name</span>{#if row.battle_name}{row.battle_name}{:else}<span class="muted">Not set</span>{/if}</td>
              <td class="cell num"><span class="cell-label">Rating</span><MonoDigits text={String(row.rating)} /></td>
              <td class="cell num"><span class="cell-label">Battles</span><MonoDigits text={String(row.battles)} /></td>
              <td class="cell num"><span class="cell-label">Streak</span><MonoDigits text={String(row.streak)} /></td>
              <td class="cell num">
                <span class="cell-label">Contest points</span>{#if row.points}<MonoDigits text={String(row.points.total)} />{:else}<span class="muted word">Off</span>{/if}
              </td>
              <td class="cell num">
                <span class="cell-label">Graded contests</span>{#if row.points}<MonoDigits text={String(row.points.contests)} />{:else}<span class="muted word">Off</span>{/if}
              </td>
              <td class="cell num last">
                <span class="cell-label">Last activity</span>{#if row.last_activity > 0}<MonoDigits text={formatDateTime(row.last_activity)} />{:else}<span class="muted word">Never</span>{/if}
              </td>
              <td class="actions">
                <button type="button" class="btn btn-quiet btn-compact" aria-label="Reset battle name of {row.name}" disabled={row.battle_name === ''} onclick={() => (ask = { kind: 'reset', row })}>Reset name</button>
                {#if row.blocked}
                  <button type="button" class="btn btn-quiet btn-compact" aria-label="Unblock {row.name}" onclick={() => (ask = { kind: 'unblock', row })}>Unblock</button>
                {:else}
                  <button type="button" class="btn btn-quiet btn-danger-quiet btn-compact" aria-label="Block {row.name}" onclick={() => openForm('block', row)}>Block</button>
                {/if}
                {#if owner}
                  <button type="button" class="btn btn-quiet btn-compact" aria-label="Edit rating of {row.name}" onclick={() => openForm('rating', row)}>Edit rating</button>
                  {#if row.points}
                    <button type="button" class="btn btn-quiet btn-compact" aria-label="Set contest points of {row.name}" onclick={() => openForm('points', row)}>Set points</button>
                  {/if}
                {/if}
              </td>
            </tr>
          {:else}
            <tr><td colspan="9" class="muted">{filter.trim() === '' ? 'There are no students yet.' : 'Nobody matches. Clear the search.'}</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if view.pages > 1}
      <div class="pager">
        <p class="muted" aria-live="polite"><MonoDigits text={`Showing ${view.first} to ${view.last} of ${shown.length}`} /></p>
        <button type="button" id="ratings-prev" class="btn btn-secondary btn-compact" disabled={view.page <= 1} onclick={() => turnStudents(-1)}>Previous</button>
        <button type="button" id="ratings-next" class="btn btn-secondary btn-compact" disabled={view.page >= view.pages} onclick={() => turnStudents(1)}>Next</button>
      </div>
    {/if}
  </section>

  <section class="section" aria-labelledby="ratings-battles">
    <h2 id="ratings-battles" tabindex="-1">Battles</h2>
    <p class="intro muted">Newest first. End battle stops a running battle for everyone, whatever the battles switch says.</p>
    <div class="table-wrap list">
      <table class="table table-stack battles">
        <thead>
          <tr>
            <th scope="col">Code</th>
            <th scope="col">State</th>
            <th scope="col">Host</th>
            <th scope="col">Players</th>
            <th scope="col">Created</th>
            <th scope="col">Result</th>
            <th scope="col"><span class="visually-hidden">Actions</span></th>
          </tr>
        </thead>
        <tbody>
          {#each battleRows as b (b.id)}
            <tr>
              <th scope="row" class="student"><span class="mono">{b.code}</span></th>
              <td class="cell"><span class="cell-label">State</span>{STATES[b.state] ?? b.state}</td>
              <td class="cell"><span class="cell-label">Host</span>{b.host}{#if b.host_battle_name}<span class="muted">&nbsp;(battle name {b.host_battle_name})</span>{/if}</td>
              <td class="cell num"><span class="cell-label">Players</span><MonoDigits text={String(b.players)} /></td>
              <td class="cell num last"><span class="cell-label">Created</span><MonoDigits text={formatDateTime(b.created_at)} /></td>
              <td class="cell">
                <span class="cell-label">Result</span>
                {#if b.state !== 'ended'}<span class="muted">None yet</span>
                {:else if !b.finalised}Waiting for scores
                {:else if b.rated}Rated
                {:else}Not rated{#if b.unrated_reason}<span class="muted">, {unratedText(b.unrated_reason)}</span>{/if}{/if}
              </td>
              <td class="actions">
                {#if b.state === 'ended'}
                  <button type="button" class="btn btn-quiet btn-compact" aria-label="View battle {b.code}" onclick={() => openBattle(b)}>View</button>
                {/if}
                {#if b.state === 'running'}
                  <button type="button" class="btn btn-quiet btn-danger-quiet btn-compact" aria-label="End battle {b.code}" onclick={() => (ask = { kind: 'end', battle: b })}>End battle</button>
                {/if}
              </td>
            </tr>
          {:else}
            <tr><td colspan="7" class="muted">No battles yet.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
    {#if battlePages > 1}
      <div class="pager">
        <p class="muted" aria-live="polite"><MonoDigits text={`Page ${battlePage} of ${battlePages}, ${countOf(battleTotal, 'battle')}`} /></p>
        <button type="button" id="battles-prev" class="btn btn-secondary btn-compact" disabled={battlePage <= 1} onclick={() => turnBattles(-1)}>Previous</button>
        <button type="button" id="battles-next" class="btn btn-secondary btn-compact" disabled={battlePage >= battlePages} onclick={() => turnBattles(1)}>Next</button>
      </div>
    {/if}
    {#if openedError}<p class="field-error" role="alert">{openedError}</p>{/if}
    {#if opened}
      {@const r = opened}
      <section class="opened" aria-labelledby="ratings-opened">
        <h3 id="ratings-opened" tabindex="-1" bind:this={openedHeading}>Battle {r.code}</h3>
        <button type="button" class="btn btn-quiet" onclick={closeBattle}>Close battle</button>
        <p class="muted">
          <MonoDigits text={`${r.minutes} minutes, ${countOf(r.problem_count, 'problem')}`} />, ended by {endedByText(r.ended_by)}.
          {#if !r.finalised}Scores are not final yet.{:else if r.rated}Rated.{:else}Not rated{#if r.unrated_reason}: {unratedText(r.unrated_reason)}{/if}.{/if}
        </p>
        <div class="table-wrap list">
          <table class="table table-stack results">
            <thead>
              <tr>
                <th scope="col">Student</th>
                <th scope="col">Place</th>
                <th scope="col">Solved</th>
                <th scope="col">Time</th>
                <th scope="col">Wrong</th>
                <th scope="col">Rating</th>
                <th scope="col">Note</th>
              </tr>
            </thead>
            <tbody>
              {#each r.players as p, i (p.user_id ?? i)}
                <tr>
                  <th scope="row" class="student">
                    <span class="real">{p.name}</span>{#if p.battle_name}<span class="muted">&nbsp;(battle name {p.battle_name})</span>{/if}
                  </th>
                  <td class="cell num"><span class="cell-label">Place</span><MonoDigits text={String(p.place)} /></td>
                  <td class="cell num"><span class="cell-label">Solved</span><MonoDigits text={String(p.solved)} /></td>
                  <td class="cell num"><span class="cell-label">Time</span><MonoDigits text={clockText(p.seconds)} /></td>
                  <td class="cell num"><span class="cell-label">Wrong</span><MonoDigits text={String(p.wrong)} /></td>
                  <td class="cell num">
                    <span class="cell-label">Rating</span>{#if p.before !== undefined && p.after !== undefined}<MonoDigits text={`${p.before} to ${p.after}`} />{:else}<span class="muted word">None</span>{/if}
                  </td>
                  <td class="cell">
                    <span class="cell-label">Note</span>{[p.gave_up ? 'Gave up' : '', p.left && !p.gave_up ? 'Left' : '', p.judge_error ? 'Judge error' : ''].filter(Boolean).join(', ')}
                  </td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      </section>
    {/if}
  </section>

  <Dialog open={form !== null} onclose={() => (form = null)} title={formCopy.title} kind="small" {busy} initialFocus={() => valueInput ?? reasonInput}>
    {#if form}
      <form class="reason-form" novalidate onsubmit={submitForm}>
        {#if form.kind === 'block'}
          <p class="muted">They are taken out of waiting rooms and cannot create or join a battle. A battle already running continues.</p>
        {:else if form.kind === 'rating'}
          <p class="muted">The next battle starts from the new rating. The old and new values are kept with your reason.</p>
        {:else}
          <p class="muted">The total is set to this number. It is stored as an adjustment with your reason, and the student sees "Adjusted by staff".</p>
        {/if}
        {#if form.kind !== 'block'}
          <div class="field">
            <label for="ratings-value">{form.kind === 'rating' ? 'New rating' : 'New total'}</label>
            <input id="ratings-value" class="input" type="text" inputmode="numeric" autocomplete="off" bind:value bind:this={valueInput} />
          </div>
        {/if}
        <div class="field">
          <label for="ratings-reason">Reason</label>
          <input id="ratings-reason" class="input" type="text" autocomplete="off" maxlength="200" bind:value={reason} bind:this={reasonInput} aria-required="true" />
        </div>
        {#if formError !== ''}<p class="field-error" role="alert">{formError}</p>{/if}
        <div class="form-actions">
          <button type="submit" class="btn {form.kind === 'block' ? 'btn-danger' : 'btn-primary'}" disabled={busy}>{formCopy.label}</button>
          <button type="button" class="btn btn-secondary" disabled={busy} onclick={() => (form = null)}>Cancel</button>
        </div>
      </form>
    {/if}
  </Dialog>

  <ConfirmDialog
    open={ask !== null}
    title={askCopy.title}
    body={askCopy.body}
    confirmLabel={askCopy.label}
    danger={askCopy.danger}
    {busy}
    onconfirm={confirmAsk}
    oncancel={() => (ask = null)}
  />
{/if}

<style>
  .sub {
    margin-top: var(--space-5);
    font-size: var(--fs-1);
  }

  .switches,
  .settings {
    display: grid;
    gap: var(--space-3);
    justify-items: start;
    margin-top: var(--space-3);
  }

  .choice {
    display: flex;
    align-items: center;
    gap: var(--space-2);
  }

  .max {
    width: 8rem;
  }

  .values {
    display: grid;
    gap: var(--space-2);
    margin: var(--space-3) 0 0;
  }

  .values div {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }

  .values dt {
    min-width: 14rem;
    color: var(--ink-muted);
  }

  .values dd {
    margin: 0;
  }

  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-3);
    margin-top: var(--space-4);
  }

  .filter {
    flex: 1 1 14rem;
    max-width: 24rem;
  }

  .list {
    margin-top: var(--space-3);
  }

  .pager {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    margin-top: var(--space-3);
  }

  .pager p {
    margin-inline-end: auto;
  }

  .student {
    font-weight: 500;
  }

  .real,
  .email,
  .blocked {
    display: block;
  }

  .email {
    font-size: var(--fs-0);
    font-weight: 400;
    overflow-wrap: anywhere;
  }

  .blocked {
    font-size: var(--fs-0);
    color: var(--bad);
  }

  .results .real {
    display: inline;
  }

  .actions {
    text-align: right;
  }

  .cell-label {
    display: none;
  }

  .word,
  .cell-label {
    font-family: var(--font-ui);
  }

  .opened {
    margin-top: var(--space-5);
  }

  .reason-form {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-3);
  }

  .form-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }

  @media (width < 768px) {
    .ratings tbody tr,
    .battles tbody tr,
    .results tbody tr {
      grid-template-columns: repeat(2, minmax(0, 1fr));
      align-items: start;
    }

    .student,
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
