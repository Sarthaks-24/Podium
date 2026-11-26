<!--
  BattleResults: /battles/:id/results, where a battle ends up (stage J3).
  It reads GET /api/battles/battles/{id}: a sentence saying whether the
  battle counted for ratings (or why not, in plain words), then a table by
  place with each player's solved count, total time, penalty, the time of
  each solve, and the rating before and after with the change. While the
  server has not finalised the battle the places are live and the ratings
  are left out under "Scores are being finalised", and the page asks again
  every few seconds until they are in. Props: `id`.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import { ApiError, errorText } from '../../lib/api';
  import { setTitle } from '../../lib/head';
  import { routeTitle } from '../../lib/routing';
  import { getResults, type Results } from './api';
  import { changeText, clockText, unratedText } from './play';

  let { id: raw }: { id: string } = $props();
  // svelte-ignore state_referenced_locally
  const id = Number.parseInt(raw, 10);

  /** How often the page asks again while the battle is not finalised. */
  const FINALISE_POLL_MS = 3000;

  let results = $state<Results | null>(null);
  let phase = $state<'loading' | 'ready' | 'gone' | 'error'>('loading');
  let error = $state('');
  let timer: ReturnType<typeof setTimeout> | undefined;
  let alive = true;

  const positions = $derived(Array.from({ length: results?.problem_count ?? 0 }, (_, i) => i + 1));
  const ordered = $derived([...(results?.players ?? [])].sort((a, b) => a.place - b.place));

  async function load() {
    try {
      const r = await getResults(id);
      if (!alive) return;
      results = r;
      phase = 'ready';
      if (!r.finalised) timer = setTimeout(() => void load(), FINALISE_POLL_MS);
    } catch (e) {
      if (!alive) return;
      if (e instanceof ApiError && e.status === 404) phase = 'gone';
      else if (results === null) {
        phase = 'error';
        error = errorText(e);
      } else timer = setTimeout(() => void load(), FINALISE_POLL_MS);
    }
  }

  const solveAt = (p: { solves: { position: number; seconds: number }[] }, n: number) => p.solves.find((s) => s.position === n)?.seconds;

  onMount(() => {
    setTitle(routeTitle('battle-results'));
    if (Number.isFinite(id) && id > 0) void load();
    else phase = 'gone';
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  });
</script>

<PageHeader title="Battle results" back={{ href: '/battles', label: 'Battles' }} />

{#if phase === 'loading'}
  <PageState kind="loading" message="Loading the results" shape="rows" />
{:else if phase === 'gone'}
  <PageState kind="missing" message="There are no results at this address. The battle may not be over, or you were not in it." parent={{ href: '/battles', label: 'Go to battles.' }} />
{:else if phase === 'error' || !results}
  <PageState kind="error" message={error} onretry={load} />
{:else}
  <p class="status" aria-live="polite">
    {#if !results.finalised}
      Scores are being finalised. The places below are live and ratings come in a moment.{#if results.unrated_reason} {unratedText(results.unrated_reason)}{/if}
    {:else if results.rated}
      This battle counted for ratings.
    {:else}
      This battle did not count for ratings. {unratedText(results.unrated_reason)}
    {/if}
  </p>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <div class="wrap" tabindex="0" role="region" aria-label="Results, scrolls sideways">
    <table class="board">
      <caption class="visually-hidden">Results of room {results.code}. Time is minutes and seconds into the battle, penalties included.</caption>
      <thead>
        <tr>
          <th scope="col" class="num">Place</th>
          <th scope="col">Player</th>
          <th scope="col" class="num">Solved</th>
          <th scope="col" class="num">Time</th>
          <th scope="col" class="num">Penalty</th>
          {#each positions as n (n)}
            <th scope="col" class="num"><span class="visually-hidden">Problem </span>{n}</th>
          {/each}
          {#if results.finalised && results.rated}
            <th scope="col" class="num">Rating before</th>
            <th scope="col" class="num">Rating after</th>
            <th scope="col" class="num">Change</th>
          {/if}
        </tr>
      </thead>
      <tbody>
        {#each ordered as p (p.name)}
          <tr class:me={p.me}>
            <td class="mono num">{p.place}</td>
            <th scope="row" class="who">
              {p.name}{#if p.me}<span class="tag"> (you)</span>{/if}{#if p.gave_up}<span class="tag"> gave up</span>{:else if p.left}<span class="tag"> left</span>{/if}{#if p.judge_error}<span class="tag"> judge error</span>{/if}
            </th>
            <td class="mono num">{p.solved}</td>
            <td class="mono num">{p.solved > 0 ? clockText(p.seconds * 1000) : '-'}</td>
            <td class="mono num">{p.penalty_seconds > 0 ? clockText(p.penalty_seconds * 1000) : '-'}</td>
            {#each positions as n (n)}
              {@const at = solveAt(p, n)}
              <td class="mono num">{at === undefined ? '-' : clockText(at * 1000)}</td>
            {/each}
            {#if results.finalised && results.rated}
              <td class="mono num">{p.before ?? '-'}</td>
              <td class="mono num">{p.after ?? '-'}</td>
              <td class="mono num">{p.change === undefined ? '-' : changeText(p.change)}</td>
            {/if}
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
{/if}

<style>
  .status {
    max-width: var(--measure-prose);
    margin-block: var(--space-4);
  }

  .wrap {
    position: relative;
    width: fit-content;
    min-width: 0;
    max-width: 100%;
    overflow-x: auto;
    border: var(--rule) solid var(--line);
    background: var(--surface);
  }

  .board {
    width: 100%;
    border-collapse: collapse;
    font-size: var(--fs-0);
  }

  .board th,
  .board td {
    padding: var(--space-2) var(--space-3);
    border-bottom: var(--rule) solid var(--line);
    text-align: left;
    vertical-align: middle;
    white-space: nowrap;
  }

  .board thead th {
    color: var(--ink-muted);
    font-weight: 600;
  }

  .board tbody tr:last-child th,
  .board tbody tr:last-child td {
    border-bottom: 0;
  }

  .num {
    text-align: right !important;
  }

  .who {
    max-width: 14rem;
    overflow: hidden;
    font-weight: 400;
    text-overflow: ellipsis;
  }

  .tag {
    color: var(--ink-muted);
  }

  .me th,
  .me td {
    background: var(--act-tint);
  }
</style>
