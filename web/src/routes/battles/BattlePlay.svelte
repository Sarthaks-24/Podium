<!--
  BattlePlay: /battles/play/:code, where the battle screen goes (stage J3).
  Until then it is a placeholder that says the battle has started and gives
  the way back, so Start has somewhere to land. Props: `code`.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import { setTitle } from '../../lib/head';
  import { routeTitle } from '../../lib/routing';

  let { code }: { code: string } = $props();

  onMount(() => setTitle(routeTitle('battle-play')));
</script>

<PageHeader title="Battle" back={{ href: '/battles', label: 'Battles' }} />
<p class="note">The battle in room <span class="mono">{code}</span> has started. The battle screen is not part of this release yet.</p>

<style>
  .note {
    max-width: var(--measure-narrow);
    margin-top: var(--space-4);
  }
</style>
