<!--
  Points: /points, the student's contest points (stage J3). From the top:
  the total in the mono face and how many graded contests were taken, what
  counts as taking part, the history (each award as "Best result: place p of
  N", removed awards with their reason and not counted, adjustments as
  "Adjusted by staff"), and the leaderboard of place, name, points and graded
  contests, with the viewer's own line marked. A student who hides from
  leaderboards still sees their own line, with a note that links to /me. A
  404 from the points route shows the off page; a 404 from the leaderboard
  (hidden by an admin) leaves its area out. Takes no props.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import MonoDigits from '../../components/MonoDigits.svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import { formatDateTime } from '../../lib/format';
  import { setTitle } from '../../lib/head';
  import { loader } from '../../lib/loader.svelte';
  import { routeTitle } from '../../lib/routing';
  import { getPointsBoard, getPointsMe, history, isMissing, shownTotal, signed, type PointsBoard, type PointsMe } from './api';

  let me = $state<PointsMe | null>(null);
  const page = loader(
    () => getPointsMe(),
    (m) => (me = m),
  );

  let board = $state<PointsBoard | null>(null);
  let live = true;

  async function loadBoard() {
    try {
      const b = await getPointsBoard();
      if (live) board = b;
    } catch (e) {
      if (live) board = isMissing(e) ? null : board;
    }
  }

  const number = (n: number) => n.toLocaleString('en-GB');
  const lines = $derived(me ? history(me) : []);
  const hiddenSelf = $derived(board !== null && board.me.place === 0 && (board.me.contests > 0 || board.me.points > 0));
  const isMine = (r: { place: number; points: number; contests: number }) => board !== null && board.me.place > 0 && r.place === board.me.place && r.points === board.me.points && r.contests === board.me.contests;

  onMount(() => {
    setTitle(routeTitle('points'));
    void page.load();
    void loadBoard();
    return () => {
      live = false;
      page.stop();
    };
  });
</script>

<PageHeader title="Contest points" lead="Points from graded contests. They only go up." />

{#if page.state === 'loading'}
  <PageState kind="loading" message="Loading your points" shape="rows" />
{:else if page.state === 'missing'}
  <PageState kind="missing" message="Contest points are off right now. An owner can switch them on." parent={{ href: '/', label: 'Back to your contests' }} />
{:else if page.state !== 'ready' || !me}
  <PageState kind="error" message={page.error} onretry={() => void page.load()} />
{:else}
  <section class="block" aria-labelledby="total-title">
    <h2 id="total-title">Your points</h2>
    <p class="total"><span class="mono figure">{number(shownTotal(me.total))}</span></p>
    <p class="muted">
      <span class="mono">{me.contests}</span> graded {me.contests === 1 ? 'contest' : 'contests'} taken.
      At least one Submit in a graded contest counts. Run does not.
    </p>
  </section>

  <section class="block" aria-labelledby="history-title">
    <h2 id="history-title">History</h2>
    {#if lines.length === 0}
      <p class="muted">Points appear when the contest is over for everyone and results are shown.</p>
    {:else}
      <ul class="history">
        {#each lines as l (l.key)}
          <li class:removed={l.kind === 'removed'}>
            <div class="what">
              <span class="title">{l.title}</span>
              {#if l.detail}<span class="muted">{l.detail}</span>{/if}
              <span class="muted"><MonoDigits text={formatDateTime(l.at)} /></span>
            </div>
            <div class="amount">
              {#if l.kind === 'removed'}
                <span class="mono struck">{l.amount}</span> <span class="muted">not counted</span>
              {:else if l.kind === 'adjusted'}
                <span class="mono">{signed(l.amount)}</span>
              {:else}
                <span class="mono">+{l.amount}</span>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  </section>

  {#if board}
    <section class="block wide" aria-labelledby="board-title">
      <h2 id="board-title">Leaderboard</h2>
      {#if board.rows.length === 0}
        <p class="muted">No one has points yet.</p>
      {:else}
        <div class="table-wrap">
          <table class="table" aria-labelledby="board-title">
            <thead>
              <tr><th scope="col">Place</th><th scope="col">Name</th><th scope="col" class="num">Points</th><th scope="col" class="num">Contests</th></tr>
            </thead>
            <tbody>
              {#each board.rows as r (r.place + r.name)}
                <tr class:mine={isMine(r)}>
                  <td class="mono">{r.place}</td>
                  <th scope="row">{r.name}{#if isMine(r)} <span class="muted">(you)</span>{/if}</th>
                  <td class="num mono">{number(r.points)}</td>
                  <td class="num mono">{r.contests}</td>
                </tr>
              {/each}
            </tbody>
          </table>
        </div>
      {/if}
      {#if hiddenSelf}
        <p class="own">
          <span>You: <span class="mono">{number(board.me.points)}</span> points, <span class="mono">{board.me.contests}</span> graded {board.me.contests === 1 ? 'contest' : 'contests'}.</span>
          <span class="muted">You are hidden from leaderboards. Change this in <a href="/me">your settings</a>.</span>
        </p>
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

  .block.wide {
    max-width: none;
  }

  .block h2 {
    font-size: var(--fs-2);
  }

  .figure {
    font-size: var(--fs-6);
    line-height: 1.1;
  }

  .history {
    list-style: none;
    padding: 0;
    margin: 0;
    display: grid;
  }

  .history li {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: var(--space-2) var(--space-4);
    padding: var(--space-3) 0;
    border-bottom: var(--rule) solid var(--line);
  }

  .what {
    display: grid;
    gap: var(--space-1);
    min-width: 0;
  }

  .title {
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .struck {
    text-decoration: line-through;
  }

  .own {
    display: grid;
    gap: var(--space-1);
    padding: var(--space-3);
    background: var(--act-tint);
  }

  .mine {
    background: var(--act-tint);
  }
</style>
