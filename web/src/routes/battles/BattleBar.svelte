<!--
  BattleBar: what the battle screen puts above the workspace (stage J3).
  As a "bar" from 1024 px it replaces the site header: the way back to
  Battles, the room code, a button for each problem (its number, and a bar
  that fills when you solved it), the clock, and the buttons Scores, Give up
  and, for the host, End battle. As a "strip" under 1024 px it is the
  problems and the clock with the buttons on a row below. The open problem
  has a border on its inline start besides the tint. Every problem button
  has a sentence for a screen reader. Props: `layout` ('bar' or 'strip'),
  `code`, `problems` ({ position, title, state }), `current`, `onpick`,
  `clock` (snippet), `onscores`, `ongiveup` (absent once you gave up),
  `onend` (host only).
-->
<script lang="ts">
  import type { Snippet } from 'svelte';

  export interface BarProblem {
    position: number;
    title: string;
    /** What the player's own cell says: solved, judging or tried. */
    state: 'solved' | 'judging' | 'tried' | 'none';
  }

  interface Props {
    layout: string;
    code: string;
    problems: BarProblem[];
    current: number;
    onpick: (position: number) => void;
    clock?: Snippet;
    onscores: () => void;
    ongiveup?: () => void;
    onend?: () => void;
  }

  let { layout, code, problems, current, onpick, clock, onscores, ongiveup, onend }: Props = $props();

  const WORDS = { solved: 'solved', judging: 'being judged', tried: 'not solved yet', none: 'not tried' } as const;
</script>

{#snippet chips()}
  <nav class="chips" aria-label="Problems">
    <ul class="problems">
      {#each problems as p (p.position)}
        <li>
          <button
            type="button"
            class="problem"
            aria-current={p.position === current ? 'true' : undefined}
            aria-label="Problem {p.position}, {p.title}, {WORDS[p.state]}"
            title={p.title}
            onclick={() => onpick(p.position)}
          >
            <span class="mono letter">{p.position}</span>
            <span class="name">{p.title}</span>
            <span class="meter" aria-hidden="true"><span class="fill" class:part={p.state === 'judging'} style:width={p.state === 'solved' ? '100%' : p.state === 'judging' ? '50%' : '0%'}></span></span>
          </button>
        </li>
      {/each}
    </ul>
  </nav>
{/snippet}

{#snippet actions()}
  <button type="button" class="btn btn-quiet btn-compact" onclick={onscores}>Scores</button>
  {#if ongiveup}<button type="button" class="btn btn-quiet btn-compact" onclick={ongiveup}>Give up</button>{/if}
  {#if onend}<button type="button" class="btn btn-quiet btn-compact" onclick={onend}>End battle</button>{/if}
{/snippet}

{#if layout === 'bar'}
  <div class="bar">
    <a class="btn btn-quiet btn-compact" href="/battles">Battles</a>
    <p class="room">Room <span class="mono">{code}</span></p>
    {@render chips()}
    {#if clock}<div class="clock">{@render clock()}</div>{/if}
    <div class="actions">{@render actions()}</div>
  </div>
{:else}
  <div class="strip">
    <div class="row">
      {@render chips()}
      {#if clock}<div class="clock">{@render clock()}</div>{/if}
    </div>
    <div class="actions">
      <a class="btn btn-quiet btn-compact" href="/battles">Battles</a>
      {@render actions()}
    </div>
  </div>
{/if}

<style>
  .bar {
    display: flex;
    align-items: center;
    gap: var(--space-2) var(--space-4);
    min-width: 0;
    padding-inline: var(--space-3);
  }

  .strip {
    display: grid;
    gap: var(--space-2);
    min-width: 0;
    padding-inline: var(--space-3);
  }

  .row {
    display: flex;
    align-items: center;
    gap: var(--space-3);
    min-width: 0;
  }

  .room {
    flex: none;
    font-weight: 600;
  }

  .chips {
    flex: 1;
    min-width: 0;
  }

  .problems {
    display: flex;
    gap: var(--space-1);
    min-width: 0;
    max-width: 100%;
    padding: 0;
    overflow-x: auto;
    list-style: none;
  }

  .problem {
    position: relative;
    display: inline-grid;
    grid-template-columns: auto auto;
    align-items: baseline;
    gap: var(--space-2);
    min-height: var(--control-h-touch);
    padding: var(--space-2) var(--space-3) var(--space-3);
    border: 0;
    border-inline-start: calc(2 * var(--rule)) solid transparent;
    border-radius: var(--radius);
    background: transparent;
    color: var(--ink);
    font: inherit;
    white-space: nowrap;
    cursor: pointer;
  }

  .problem:hover {
    background: var(--surface-2);
  }

  .problem[aria-current='true'] {
    border-inline-start-color: var(--act);
    background: var(--act-tint);
    font-weight: 600;
  }

  .letter {
    font-weight: 400;
  }

  .name {
    max-width: 9rem;
    overflow: hidden;
    color: var(--ink-muted);
    font-size: var(--fs-0);
    text-overflow: ellipsis;
  }

  .meter {
    position: absolute;
    right: var(--space-3);
    bottom: var(--space-2);
    left: var(--space-3);
    height: calc(2 * var(--rule));
    background: var(--line);
  }

  .fill {
    display: block;
    height: 100%;
    background: var(--ok);
  }

  .fill.part {
    background: var(--part);
  }

  .clock {
    flex: none;
  }

  .actions {
    display: flex;
    flex: none;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-1);
  }
</style>
