<!--
  NewBattle: /battles/new, where a student sets up a room (stage J2). It
  reads the pool (GET /api/battles/pool) for the topic and difficulty counts,
  shows RoomForm, and on Create room goes to the waiting room. Battles off
  (404) and a blocked student (403 battle_blocked) get their own page; any
  other refusal, such as a contest running or a room already open, is
  shown above the buttons in the server's words. Takes no props.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import { ApiError, errorText } from '../../lib/api';
  import { setTitle } from '../../lib/head';
  import { loader } from '../../lib/loader.svelte';
  import { navigate } from '../../lib/router.svelte';
  import { routeTitle } from '../../lib/routing';
  import { showToast } from '../../lib/toast.svelte';
  import { createRoom, getPool, isBlocked, roomPath, type Pool, type RoomSettings } from './api';
  import Refusal from './Refusal.svelte';
  import type { BanNote } from '../../lib/bans';
  import RoomForm from './RoomForm.svelte';

  let pool = $state<Pool | null>(null);
  const page = loader(
    () => getPool(),
    (p) => (pool = p),
  );

  const start: RoomSettings = { topics: [], difficulty: 'mixed', problems: 3, minutes: 30, rated: true };
  let busy = $state(false);
  let error = $state('');
  let fields = $state<Record<string, string>>({});
  let blocked = $state(false);
  let ban = $state<BanNote | null>(null);

  async function create(settings: RoomSettings) {
    busy = true;
    error = '';
    fields = {};
    try {
      const room = await createRoom(settings);
      if (room.note) showToast(room.note);
      navigate(roomPath(room));
    } catch (e) {
      if (isBlocked(e)) {
        blocked = true;
        ban = e instanceof ApiError ? e.ban : null;
      }
      else {
        error = errorText(e);
        if (e instanceof ApiError) fields = { ...e.fields };
      }
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    setTitle(routeTitle('battle-new'));
    void page.load();
    return () => page.stop();
  });
</script>

<PageHeader title="New battle" back={{ href: '/battles', label: 'Battles' }} lead="Choose what to play, then share the room code." />

{#if blocked}
  <Refusal kind="blocked" {ban} />
{:else if page.state === 'loading'}
  <PageState kind="loading" message="Loading topics" shape="rows" />
{:else if page.state === 'missing'}
  <Refusal kind="off" />
{:else if page.state !== 'ready' || !pool}
  <PageState kind={page.state === 'forbidden' ? 'forbidden' : 'error'} message={page.error} onretry={() => void page.load()} />
{:else if pool.eligible === 0}
  <PageState kind="empty" message="No problems are open for battles yet. Ask an organiser to allow some." />
{:else}
  <RoomForm {pool} value={start} submitLabel="Create room" {busy} {error} {fields} onsubmit={create} />
{/if}
