<!--
  Battles: /battles, the student's page for rating battles (stage J2). From
  the top: your rating in the mono face with the change of the last battle,
  your win streak and battle count; Play, with Create room and a field to
  join a room by its 4-character code (typed in any case); your battle name,
  the name other players see; and the leaderboard of place, player, rating
  and battles. The rating and the leaderboard come from routes of a later
  stage: a 404 from either hides that area, and so do they while the server
  lacks them. Every role has a battle name. A 404 from the battle name shows
  the off page only when the battles route for topics answers 404 too; if
  topics answer, the page says it could not be found. Takes no props.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import { formatDateTime } from '../../lib/format';
  import { setTitle } from '../../lib/head';
  import { ApiError, getJSON } from '../../lib/api';
  import type { BanNote } from '../../lib/bans';
  import { loader } from '../../lib/loader.svelte';
  import { navigate } from '../../lib/router.svelte';
  import { routeTitle } from '../../lib/routing';
  import { session } from '../../lib/session.svelte';
  import { getBattleName, getLeaderboard, getMyBattles, isMissing, normaliseCode, validCode, type BattleLeaderboard, type BattleMe } from './api';
  import BattleName from './BattleName.svelte';
  import Refusal from './Refusal.svelte';

  let name = $state('');
  let switchedOff = $state(true);
  let ban = $state<BanNote | null>(null);
  const page = loader(
    async () => {
      ban = null;
      try {
        return await getBattleName();
      } catch (e) {
        if (e instanceof ApiError && e.ban) ban = e.ban;
        throw e;
      }
    },
    (n) => (name = n.name),
  );

  /** On a 404 from the name, tells battles off (topics 404 too) from a name route that is missing alone. */
  async function checkOff() {
    switchedOff = await getJSON('/api/battles/topics').then(
      () => false,
      (e) => isMissing(e),
    );
  }

  let me = $state<BattleMe | null>(null);
  let meState = $state<'loading' | 'ready' | 'hidden' | 'error'>('loading');
  let board = $state<BattleLeaderboard | null>(null);
  let boardState = $state<'loading' | 'ready' | 'hidden' | 'error'>('loading');
  let live = true;

  async function loadAreas() {
    const [m, b] = await Promise.allSettled([getMyBattles(), getLeaderboard()]);
    if (!live) return;
    if (m.status === 'fulfilled') {
      me = m.value;
      meState = 'ready';
    } else meState = isMissing(m.reason) ? 'hidden' : 'error';
    if (b.status === 'fulfilled') {
      board = b.value;
      boardState = 'ready';
    } else boardState = isMissing(b.reason) ? 'hidden' : 'error';
  }

  let typed = $state('');
  let joinError = $state('');

  function join(e: SubmitEvent) {
    e.preventDefault();
    const code = normaliseCode(typed);
    if (!validCode(code)) {
      joinError = 'Enter the 4-character room code.';
      return;
    }
    joinError = '';
    navigate(`/battles/join/${encodeURIComponent(code)}`);
  }

  const number = (n: number) => n.toLocaleString('en-GB');
  const change = (n: number) => (n > 0 ? `+${n}` : String(n));

  onMount(() => {
    setTitle(routeTitle('battles'));
    void page.load();
    void loadAreas();
    return () => {
      live = false;
      page.stop();
    };
  });
</script>

<PageHeader title="Battles" lead="Race other students on the same problems." />

{#if page.state === 'loading'}
  <PageState kind="loading" message="Loading battles" shape="rows" />
{:else if page.state === 'missing'}
  {#await checkOff()}
    <PageState kind="loading" message="Loading battles" shape="rows" />
  {:then}
    {#if switchedOff}
      <Refusal kind="off" />
    {:else}
      <PageState kind="missing" message="Your battle name could not be found. Reload the page, or sign out and sign in again." parent={{ href: session.user?.role === 'student' ? '/' : '/admin/contests', label: 'Back to your contests' }} />
    {/if}
  {/await}
{:else if page.state === 'forbidden'}
  <Refusal kind="blocked" {ban} />
{:else if page.state !== 'ready'}
  <PageState kind="error" message={page.error} onretry={() => void page.load()} />
{:else}
  {#if meState === 'ready' && me}
    <section class="block" aria-labelledby="rating-title">
      <h2 id="rating-title">Your rating</h2>
      <p class="rating">
        <span class="mono figure">{number(me.rating)}</span>
        {#if me.last_change !== null}
          <span class="change" class:up={me.last_change > 0} class:down={me.last_change < 0}><span class="mono">{change(me.last_change)}</span> last battle</span>
        {/if}
      </p>
      <p class="muted">Win streak <span class="mono">{me.streak}</span>. <span class="mono">{me.battles}</span> {me.battles === 1 ? 'battle' : 'battles'}.</p>
      {#each me.adjustments ?? [] as a (a.at)}
        <p class="muted">{a.note}: <span class="mono">{change(a.delta)}</span>, {formatDateTime(a.at)}.</p>
      {/each}
    </section>
  {/if}

  <section class="block" aria-labelledby="play-title">
    <h2 id="play-title">Play</h2>
    <p class="action-row"><a class="btn btn-primary" href="/battles/new">Create room</a></p>
    <form class="join" onsubmit={join} novalidate>
      <div class="field">
        <label for="join-code">Join with a room code</label>
        <div class="row">
          <input
            id="join-code"
            class="input mono code"
            type="text"
            autocomplete="off"
            autocapitalize="characters"
            spellcheck="false"
            maxlength="4"
            value={typed}
            oninput={(e) => (typed = normaliseCode(e.currentTarget.value))}
            aria-describedby="join-help{joinError ? ' join-error' : ''}"
            aria-invalid={joinError ? 'true' : undefined}
          />
          <button type="submit" class="btn btn-secondary">Join room</button>
        </div>
        <p id="join-help" class="field-help">The host shares the code or a link. Capital letters do not matter.</p>
        {#if joinError}<p id="join-error" class="field-error" role="alert">{joinError}</p>{/if}
      </div>
    </form>
  </section>

  <section class="block" aria-labelledby="name-title">
    <h2 id="name-title">Your battle name</h2>
    <BattleName {name} onsaved={(n) => (name = n)} />
  </section>

  {#if boardState === 'ready' && board}
    <section class="block" aria-labelledby="board-title">
      <h2 id="board-title">Leaderboard</h2>
      {#if board.rows.length === 0}
        <p class="muted">No one has a rating yet. Play a rated battle to be the first.</p>
      {:else}
        <div class="table-wrap">
          <table class="table">
            <thead>
              <tr><th scope="col">Place</th><th scope="col">Player</th><th scope="col" class="num">Rating</th><th scope="col" class="num">Battles</th></tr>
            </thead>
            <tbody>
              {#each board.rows as r (r.place + r.name)}
                <tr class:mine={r.me}>
                  <td class="mono">{r.place}</td>
                  <th scope="row">{r.name}{#if r.me} <span class="muted">(you)</span>{/if}</th>
                  <td class="num mono">{number(r.rating)}</td>
                  <td class="num mono">{r.battles}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
    </section>
  {/if}
{/if}

<style>
  .block {
    display: grid;
    gap: var(--space-3);
    max-width: var(--measure-form);
    margin-top: var(--space-6);
  }

  .block h2 {
    font-size: var(--fs-2);
  }

  .rating {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-1) var(--space-3);
  }

  .figure {
    font-size: var(--fs-6);
    line-height: 1.1;
  }

  .change.up {
    color: var(--ok);
  }

  .change.down {
    color: var(--bad);
  }

  .join .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .join .code {
    flex: 0 1 8rem;
    min-width: 0;
    letter-spacing: 0.15em;
  }

  .mine {
    background: var(--act-tint);
  }
</style>
