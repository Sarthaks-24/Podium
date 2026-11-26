<!--
  BattleName: the student's battle name, shown in rooms and boards instead
  of their real name. A field with Save name; the server's sentence for a
  name that is taken or not allowed shows under the field. Props: `name`
  (the current name), `onsaved(name)`.
-->
<script lang="ts">
  import { ApiError, errorText } from '../../lib/api';
  import { showToast } from '../../lib/toast.svelte';
  import { putBattleName } from './api';

  let { name, onsaved }: { name: string; onsaved: (name: string) => void } = $props();

  const id = $props.id();
  // svelte-ignore state_referenced_locally
  let draft = $state(name);
  let busy = $state(false);
  let error = $state('');

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
    try {
      const saved = await putBattleName(draft);
      draft = saved.name;
      onsaved(saved.name);
      showToast('Battle name saved');
    } catch (err) {
      error = err instanceof ApiError && err.fields.name ? err.fields.name : errorText(err);
    } finally {
      busy = false;
    }
  }
</script>

<form class="name-form" onsubmit={save} novalidate>
  <div class="field">
    <label for="{id}-name">Battle name</label>
    <div class="row">
      <input
        id="{id}-name"
        class="input"
        type="text"
        autocomplete="off"
        maxlength="20"
        bind:value={draft}
        aria-describedby="{id}-help{error ? ` ${id}-error` : ''}"
        aria-invalid={error ? 'true' : undefined}
      />
      <button type="submit" class="btn btn-secondary" aria-disabled={busy ? 'true' : undefined}>Save name</button>
    </div>
    <p id="{id}-help" class="field-help">Other players see this name, not your own. 3 to 20 letters, digits, spaces, _ or -.</p>
    {#if error}<p id="{id}-error" class="field-error" role="alert">{error}</p>{/if}
  </div>
</form>

<style>
  .name-form {
    max-width: var(--measure-narrow);
  }

  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2);
  }

  .row .input {
    flex: 1 1 12rem;
    min-width: 0;
  }
</style>
