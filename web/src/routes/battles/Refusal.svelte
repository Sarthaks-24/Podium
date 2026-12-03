<!--
  Refusal: what a battles screen shows when the server will not let the
  student in. `kind` "off": battles are switched off (the student routes
  answer 404). `kind` "blocked": an admin has blocked this student from
  battles; with `ban` it says until when. Props: `kind`, `ban`.
-->
<script lang="ts">
  import PageState from '../../components/PageState.svelte';
  import { banMessage, type BanNote } from '../../lib/bans';

  let { kind, ban = null }: { kind: 'off' | 'blocked'; ban?: BanNote | null } = $props();
</script>

{#if kind === 'blocked'}
  <PageState kind="empty" message={ban ? banMessage(ban) : "You can't play battles right now. Ask an admin."} />
{:else}
  <PageState kind="missing" message="Battles are off right now. An owner can switch them on." parent={{ href: '/', label: 'Back to your contests' }} />
{/if}
