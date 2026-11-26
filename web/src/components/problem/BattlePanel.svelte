<!--
  BattlePanel: the problem editor's "Battles" block on the Checking tab.
  One switch (Allowed in battles) and the topics the problem is tagged
  with. It saves on its own button through PUT /api/admin/problems/{id}/battle
  and does not touch the problem's statement, tests or validation, so it
  stays usable on a validated problem without making it unvalidated. The
  server's field error for topics shows under the list. Props: `id`,
  `allowed` and `topics` (what the server holds), `validated` and `onsaved`
  (called with the saved values).
-->
<script lang="ts">
  import { ApiError, errorText } from '../../lib/api';
  import Icon from '../Icon.svelte';
  import { BATTLE_TOPICS, saveBattle, topicList } from '../../lib/battles';
  import { showToast } from '../../lib/toast.svelte';

  interface Props {
    id: number;
    allowed: boolean;
    topics: string[];
    validated: boolean;
    onsaved: (allowed: boolean, topics: string[]) => void;
  }

  let { id, allowed, topics, validated, onsaved }: Props = $props();

  let wantAllowed = $state(false);
  let wantTopics = $state<string[]>([]);
  let busy = $state(false);
  let open = $state(false);
  let topicsError = $state('');
  let failure = $state('');

  // The server's copy is the starting point, and again after a reload of the problem.
  $effect(() => {
    wantAllowed = allowed;
    wantTopics = [...topics];
  });

  const dirty = $derived(wantAllowed !== allowed || BATTLE_TOPICS.some((t) => wantTopics.includes(t.id) !== topics.includes(t.id)));

  function toggle(topic: string, on: boolean) {
    wantTopics = on ? [...wantTopics, topic] : wantTopics.filter((t) => t !== topic);
  }

  async function save() {
    busy = true;
    topicsError = '';
    failure = '';
    try {
      const out = await saveBattle(id, wantAllowed, wantTopics);
      onsaved(out.battle_allowed, out.battle_topics);
      showToast(out.battle_allowed ? 'Allowed in battles' : 'Not allowed in battles');
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) return;
      open = true;
      if (e instanceof ApiError && e.fields.topics) topicsError = e.fields.topics;
      else failure = errorText(e);
    } finally {
      busy = false;
    }
  }
</script>

<details id="battles" class="battle" bind:open>
  <summary>
    <h2 id="battle-title" class="summary-title">Battles <Icon name="chevron-down" /></h2>
    <span class="muted small">{allowed ? `Allowed: ${topicList(topics) || 'no topic'}` : 'Not allowed'}</span>
  </summary>
  <div class="body">
  <p class="field-help" id="battle-help">
    A battle can use this problem when it is allowed, has at least one topic, is validated, and is not in a contest that is still open for someone.
    {#if !validated}It is not validated yet.{/if}
  </p>
  <label class="choice">
    <input type="checkbox" bind:checked={wantAllowed} aria-describedby="battle-help" />
    Allowed in battles
  </label>
  <fieldset class="topics" aria-describedby={topicsError ? 'battle-topics-error' : undefined}>
    <legend>Topics</legend>
    <div class="checks">
      {#each BATTLE_TOPICS as t (t.id)}
        <label class="choice">
          <input type="checkbox" checked={wantTopics.includes(t.id)} onchange={(e) => toggle(t.id, e.currentTarget.checked)} />
          {t.name}
        </label>
      {/each}
    </div>
    {#if topicsError}<p id="battle-topics-error" class="field-error">{topicsError}</p>{/if}
  </fieldset>
  <div class="actions">
    <button type="button" class="btn btn-secondary" disabled={busy || !dirty} onclick={save}>Save battle settings</button>
  </div>
  {#if failure}<p class="field-error" role="alert">{failure}</p>{/if}
  </div>
</details>

<style>
  .battle {
    max-width: var(--measure-form);
    margin-top: var(--space-6);
    padding-top: var(--space-4);
    border-top: var(--rule) solid var(--line);
  }

  .battle summary {
    display: grid;
    gap: var(--space-1);
    width: fit-content;
    max-width: 100%;
    border-radius: var(--radius);
    cursor: pointer;
    list-style: none;
  }

  .battle summary::-webkit-details-marker {
    display: none;
  }

  .summary-title {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--fs-sub);
    font-weight: 600;
    line-height: var(--lh-tight);
  }

  .summary-title :global(svg) {
    transition: transform var(--dur-fast) var(--ease);
  }

  .battle[open] .summary-title :global(svg) {
    transform: rotate(180deg);
  }

  .body {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-4);
  }

  .topics {
    display: grid;
    gap: var(--space-2);
    min-width: 0;
    padding: 0;
    border: 0;
  }

  .topics legend {
    margin-bottom: var(--space-2);
    padding: 0;
    font-size: var(--fs-0);
    font-weight: 500;
  }

  .checks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1) var(--space-5);
  }

  .choice {
    display: inline-flex;
    align-items: center;
    gap: var(--space-2);
    min-height: var(--control-h);
    cursor: pointer;
  }

  .choice input {
    flex: none;
    width: var(--space-4);
    height: var(--space-4);
    margin: 0;
    accent-color: var(--act);
  }
</style>
