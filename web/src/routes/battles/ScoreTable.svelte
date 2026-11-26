<!--
  ScoreTable: the live table of a battle (stage J3), one row per player by
  place with the solved count, the total time with penalties and one cell
  per problem: the time of the solve, "..." while a Submit is judged, or
  the number of wrong tries. It is a real table; the summary line above it
  is a polite live region, so a change of your place is spoken once and
  the cells are not. Each cell has the full words for a screen reader.
  Props: `list` (Standing[] from play.ts), `positions` (problem numbers),
  `titles` (problem titles by position) and `summary` (the sentence).
-->
<script lang="ts">
  import { cellShort, cellText, clockText, type Standing } from './play';

  interface Props {
    list: Standing[];
    positions: number[];
    titles: Record<number, string>;
    summary: string;
  }

  let { list, positions, titles, summary }: Props = $props();
</script>

<p class="summary" aria-live="polite" data-testid="battle-summary">{summary}</p>
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div class="wrap" tabindex="0" role="region" aria-label="Scores, scrolls sideways">
  <table class="board">
    <caption class="visually-hidden">Scores. Time is minutes and seconds into the battle, and each wrong try adds 5 minutes to a problem you solve.</caption>
    <thead>
      <tr>
        <th scope="col" class="num">Place</th>
        <th scope="col">Player</th>
        <th scope="col" class="num">Solved</th>
        <th scope="col" class="num">Time</th>
        {#each positions as p (p)}
          <th scope="col" class="num" title={titles[p] ?? ''}><span class="visually-hidden">Problem </span>{p}</th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each list as s (s.row.name)}
        <tr class:me={s.me}>
          <td class="mono num">{s.place}</td>
          <th scope="row" class="who">
            {s.row.name}{#if s.me}<span class="tag"> (you)</span>{/if}{#if s.row.gave_up}<span class="tag"> gave up</span>{:else if s.row.left}<span class="tag"> left</span>{/if}
          </th>
          <td class="mono num">{s.solved}</td>
          <td class="mono num">{s.solved > 0 ? clockText(s.totalMs) : '-'}</td>
          {#each s.cells as c (c.position)}
            <td class="mono num cell" class:solved={c.solved} class:pending={c.pending}>
              <span aria-hidden="true">{cellShort(c)}</span><span class="visually-hidden">{cellText(c)}</span>
            </td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .summary {
    margin-bottom: var(--space-3);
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

  .cell.solved {
    font-weight: 600;
  }
</style>
