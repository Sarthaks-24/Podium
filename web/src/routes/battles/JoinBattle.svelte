<!--
  JoinBattle: /battles/join/:code, the address of the invite link (stage J2).
  Opening it joins the room with that code and goes to the waiting room (or
  to the battle when the room is already running and the student is
  coming back). Refusals are shown in place in the server's words: a full
  room, a room that has started, a blocked student. A code that no room has
  says so; when battles are off the off page shows instead. Props: `code`.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import { ApiError, errorText } from '../../lib/api';
  import { setTitle } from '../../lib/head';
  import { navigate } from '../../lib/router.svelte';
  import { routeTitle } from '../../lib/routing';
  import { battlesAreOff, isBlocked, isMissing, joinRoom, normaliseCode, roomPath, validCode } from './api';
  import Refusal from './Refusal.svelte';
  import type { BanNote } from '../../lib/bans';

  let { code }: { code: string } = $props();
  let phase = $state<'joining' | 'off' | 'blocked' | 'failed'>('joining');
  let ban = $state<BanNote | null>(null);
  let message = $state('');

  async function join() {
    const wanted = normaliseCode(code);
    if (!validCode(wanted)) {
      message = 'That is not a room code. A code has 4 letters or digits.';
      phase = 'failed';
      return;
    }
    phase = 'joining';
    try {
      const room = await joinRoom(wanted);
      navigate(roomPath(room), { replace: true });
    } catch (e) {
      if (isBlocked(e)) {
        phase = 'blocked';
        ban = e instanceof ApiError ? e.ban : null;
      }
      else if (isMissing(e)) {
        if (await battlesAreOff()) phase = 'off';
        else {
          message = 'No room has that code. Check it with the host.';
          phase = 'failed';
        }
      } else {
        message = errorText(e);
        phase = 'failed';
      }
    }
  }

  onMount(() => {
    setTitle(routeTitle('battle-join'));
    void join();
  });
</script>

<PageHeader title="Join a battle" back={{ href: '/battles', label: 'Battles' }} />

{#if phase === 'joining'}
  <PageState kind="loading" message="Joining the room" delay={0} />
{:else if phase === 'off'}
  <Refusal kind="off" />
{:else if phase === 'blocked'}
  <Refusal kind="blocked" {ban} />
{:else}
  <div class="banner banner-error msg" role="alert"><p>{message}</p></div>
  <p class="action-row again">
    <button type="button" class="btn btn-secondary" onclick={() => void join()}>Try again</button>
    <a class="btn btn-secondary" href="/battles">Back to Battles</a>
  </p>
{/if}

<style>
  .msg {
    max-width: var(--measure-narrow);
    margin-top: var(--space-4);
  }

  .again {
    margin-top: var(--space-3);
  }
</style>
