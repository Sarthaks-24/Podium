<!--
  RoomForm: the settings of a battle room, for the host making one
  (/battles/new) and for the host changing a waiting room. Topics with
  their eligible counts (a topic with none cannot be picked), difficulty
  with the counts for the chosen topics, how many problems (capped by what
  matches, at most 5), minutes (10 to 90), and Rated or Unrated with one line
  each. A sentence under the fields says how many problems match. Props:
  `pool` (GET /api/battles/pool), `value` (the starting settings),
  `submitLabel`, `busy`, `error` (the server's sentence, shown in place),
  `fields` (the server's sentences by field name), `onsubmit(settings)`,
  and `oncancel` (adds a Cancel button).
-->
<script lang="ts">
  import {
    DIFFICULTIES,
    MINUTES_MAX,
    MINUTES_MIN,
    PROBLEMS_MAX,
    matchSentence,
    matching,
    problemCap,
    type Pool,
    type RoomSettings,
  } from './api';

  interface Props {
    pool: Pool;
    value: RoomSettings;
    submitLabel: string;
    busy?: boolean;
    error?: string;
    fields?: Record<string, string>;
    onsubmit: (settings: RoomSettings) => void;
    oncancel?: () => void;
  }

  let { pool, value, submitLabel, busy = false, error = '', fields = {}, onsubmit, oncancel }: Props = $props();

  const id = $props.id();
  // The form starts from `value` and then belongs to the person typing.
  // svelte-ignore state_referenced_locally
  let topics = $state<string[]>([...value.topics]);
  // svelte-ignore state_referenced_locally
  let difficulty = $state(value.difficulty);
  // svelte-ignore state_referenced_locally
  let problems = $state(value.problems);
  // svelte-ignore state_referenced_locally
  let minutes = $state(value.minutes);
  // svelte-ignore state_referenced_locally
  let rated = $state(value.rated);
  let minutesError = $state('');

  const match = $derived(matching(pool, topics, difficulty));
  const cap = $derived(problemCap(match.count));
  const canSubmit = $derived(topics.length > 0 && match.count > 0 && !busy);

  // Fewer matches than problems asked for: lower the number, as the server would.
  $effect(() => {
    if (cap > 0 && problems > cap) problems = cap;
  });

  function countFor(d: (typeof DIFFICULTIES)[number]['id']): number {
    return matching(pool, topics, d).count;
  }

  function toggle(topic: string, on: boolean) {
    topics = on ? [...topics, topic] : topics.filter((t) => t !== topic);
  }

  function submit(e: SubmitEvent) {
    e.preventDefault();
    minutesError = '';
    if (!Number.isInteger(minutes) || minutes < MINUTES_MIN || minutes > MINUTES_MAX) {
      minutesError = `Choose from ${MINUTES_MIN} to ${MINUTES_MAX} minutes.`;
      return;
    }
    if (!canSubmit) return;
    onsubmit({ topics: pool.topics.filter((t) => topics.includes(t.id)).map((t) => t.id), difficulty, problems: Math.max(1, Math.min(problems, cap)), minutes, rated });
  }
</script>

<form class="form" onsubmit={submit} novalidate>
  <fieldset class="group" aria-describedby={fields.topics ? `${id}-topics-error` : undefined}>
    <legend>Topics</legend>
    <div class="topics">
      {#each pool.topics as t (t.id)}
        <label class="choice" class:off={t.total === 0}>
          <input type="checkbox" checked={topics.includes(t.id)} disabled={t.total === 0} onchange={(e) => toggle(t.id, e.currentTarget.checked)} />
          <span>{t.name}</span>
          <span class="count mono">{t.total}</span>
        </label>
      {/each}
    </div>
    <p class="field-help">The number is how many problems a topic has. Choose at least one.</p>
    {#if fields.topics}<p id="{id}-topics-error" class="field-error">{fields.topics}</p>{/if}
  </fieldset>

  <fieldset class="group">
    <legend>Difficulty</legend>
    <div class="row">
      {#each DIFFICULTIES as d (d.id)}
        <label class="choice">
          <input type="radio" name="{id}-difficulty" value={d.id} checked={difficulty === d.id} onchange={() => (difficulty = d.id)} />
          <span>{d.label}</span>
          <span class="count mono">{countFor(d.id)}</span>
        </label>
      {/each}
    </div>
    {#if fields.difficulty}<p class="field-error">{fields.difficulty}</p>{/if}
  </fieldset>

  <div class="pair">
    <div class="field">
      <label for="{id}-problems">Problems</label>
      <input
        id="{id}-problems"
        class="input"
        type="number"
        inputmode="numeric"
        min="1"
        max={Math.max(1, cap)}
        bind:value={problems}
        aria-describedby="{id}-problems-help"
        aria-invalid={fields.problems ? 'true' : undefined}
      />
      <p id="{id}-problems-help" class="field-help">From 1 to {Math.max(1, Math.min(PROBLEMS_MAX, cap))}.</p>
      {#if fields.problems}<p class="field-error">{fields.problems}</p>{/if}
    </div>
    <div class="field">
      <label for="{id}-minutes">Minutes</label>
      <input
        id="{id}-minutes"
        class="input"
        type="number"
        inputmode="numeric"
        min={MINUTES_MIN}
        max={MINUTES_MAX}
        bind:value={minutes}
        aria-describedby="{id}-minutes-help"
        aria-invalid={minutesError || fields.minutes ? 'true' : undefined}
      />
      <p id="{id}-minutes-help" class="field-help">From {MINUTES_MIN} to {MINUTES_MAX}.</p>
      {#if minutesError || fields.minutes}<p class="field-error">{minutesError || fields.minutes}</p>{/if}
    </div>
  </div>

  <fieldset class="group">
    <legend>Rating</legend>
    <label class="choice block">
      <input type="radio" name="{id}-rated" checked={rated} onchange={() => (rated = true)} />
      <span>Rated</span>
      <span class="why">Your rating changes if at least 2 players solve a problem.</span>
    </label>
    <label class="choice block">
      <input type="radio" name="{id}-rated" checked={!rated} onchange={() => (rated = false)} />
      <span>Unrated</span>
      <span class="why">Practice with friends. Nobody's rating changes.</span>
    </label>
  </fieldset>

  <p class="match" role="status">{matchSentence(match, topics.length)}</p>
  {#if error}<div class="banner banner-error" role="alert"><p>{error}</p></div>{/if}

  <div class="action-row">
    <button type="submit" class="btn btn-primary" aria-disabled={canSubmit ? undefined : 'true'}>{submitLabel}</button>
    {#if oncancel}<button type="button" class="btn btn-secondary" onclick={oncancel}>Cancel</button>{/if}
  </div>
</form>

<style>
  .form {
    display: grid;
    gap: var(--space-5);
    max-width: var(--measure-form);
    margin-top: var(--space-5);
  }

  .group {
    display: grid;
    gap: var(--space-2);
    min-width: 0;
    margin: 0;
    padding: 0;
    border: 0;
  }

  legend {
    padding: 0;
    margin-bottom: var(--space-2);
    font-size: var(--fs-0);
    font-weight: 500;
  }

  .topics,
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-5);
  }

  .choice {
    display: inline-flex;
    align-items: baseline;
    gap: var(--space-2);
  }

  .choice.block {
    display: grid;
    grid-template-columns: auto auto minmax(0, 1fr);
    align-items: baseline;
  }

  .choice.off {
    color: var(--ink-faint);
  }

  .count,
  .why {
    color: var(--ink-muted);
    font-size: var(--fs-0);
  }

  .pair {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(10rem, 1fr));
    gap: var(--space-4);
    max-width: var(--measure-narrow);
  }

  .match {
    color: var(--ink-muted);
  }
</style>
