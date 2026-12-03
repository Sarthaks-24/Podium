<!--
  WaitingRoom: /battles/room/:code, the room everyone sees after joining
  and before the host starts (stage J2). The code is shown large in the
  mono face with Copy code and Copy link (the link is /battles/join/CODE and
  joins on open), then the settings in one line, who has joined against the
  room's cap, and the buttons: Start battle (host only), Leave room, and
  for the host Change settings, which opens RoomForm in place. The room is
  read through watchRoom (live.ts), which polls until stage H brings the
  live event. A started room moves everyone to /battles/play/:code. A
  student who opens the address without being in the room sees Join room.
  A room that ended, closed or never was shows a plain sentence and a link
  back. Props: `code`.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import Icon from '../../components/Icon.svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import { ApiError, NETWORK_MESSAGE, errorText } from '../../lib/api';
  import { setTitle } from '../../lib/head';
  import { navigate } from '../../lib/router.svelte';
  import { routeTitle } from '../../lib/routing';
  import { showToast } from '../../lib/toast.svelte';
  import {
    battlesAreOff,
    changeRoom,
    getPool,
    inviteLink,
    isBlocked,
    joinRoom,
    leaveRoom,
    normaliseCode,
    present,
    roomPath,
    settingsLine,
    startRoom,
    type Pool,
    type Room,
    type RoomSettings,
  } from './api';
  import { watchRoom } from './live';
  import Refusal from './Refusal.svelte';
  import type { BanNote } from '../../lib/bans';
  import RoomForm from './RoomForm.svelte';

  let { code: raw }: { code: string } = $props();
  // svelte-ignore state_referenced_locally
  const code = normaliseCode(raw);

  let room = $state<Room | null>(null);
  let phase = $state<'loading' | 'ready' | 'gone' | 'off' | 'blocked' | 'error'>('loading');
  let ban = $state<BanNote | null>(null);
  let loadError = $state('');
  let pool = $state<Pool | null>(null);
  let editing = $state(false);
  let busy = $state(false);
  let error = $state('');
  let fields = $state<Record<string, string>>({});

  const names = $derived(new Map((pool?.topics ?? []).map((t) => [t.id, t.name])));
  const players = $derived(room ? present(room) : []);
  const full = $derived(room !== null && players.length >= room.players_max);
  const waiting = $derived(room?.state === 'waiting');
  const host = $derived(room?.you.host === true);
  const joined = $derived(room?.you.player === true && !room.you.left);
  const link = $derived(inviteLink(typeof window === 'undefined' ? '' : window.location.origin, code));

  function accept(r: Room) {
    room = r;
    phase = 'ready';
    if (r.state === 'running' && r.you.player) navigate(roomPath(r), { replace: true });
  }

  async function gone(e: unknown) {
    if (e instanceof ApiError && e.status === 404) phase = (await battlesAreOff()) ? 'off' : 'gone';
    else if (room === null) {
      phase = 'error';
      loadError = e instanceof ApiError && e.code === 'network' ? NETWORK_MESSAGE : errorText(e);
    }
  }

  async function loadPool() {
    try {
      pool = await getPool();
    } catch {
      // Topic names fall back to their ids; the settings form says why it cannot open.
    }
  }

  async function copy(text: string, said: string) {
    try {
      await navigator.clipboard.writeText(text);
      showToast(said);
    } catch {
      showToast('Copy did not work here. Select the text and copy it yourself.', 'error');
    }
  }

  async function act(run: () => Promise<void>) {
    busy = true;
    error = '';
    fields = {};
    try {
      await run();
    } catch (e) {
      if (isBlocked(e)) {
        phase = 'blocked';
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

  const start = () =>
    act(async () => {
      const r = await startRoom(code);
      if (r.note) showToast(r.note);
      accept(r);
    });

  const leave = () =>
    act(async () => {
      await leaveRoom(code);
      navigate('/battles');
    });

  const join = () => act(async () => accept(await joinRoom(code)));

  const save = (s: RoomSettings) =>
    act(async () => {
      const r = await changeRoom(code, s);
      accept(r);
      editing = false;
      showToast(r.note ?? 'Settings saved');
    });

  onMount(() => {
    setTitle(routeTitle('battle-room'));
    void loadPool();
    return watchRoom(code, { room: accept, error: (e) => void gone(e) });
  });
</script>

<PageHeader title="Waiting room" back={{ href: '/battles', label: 'Battles' }} />

{#if phase === 'blocked'}
  <Refusal kind="blocked" {ban} />
{:else if phase === 'off'}
  <Refusal kind="off" />
{:else if phase === 'gone'}
  <PageState kind="missing" message="This room has closed, or no room has that code." parent={{ href: '/battles', label: 'Back to Battles' }} />
{:else if phase === 'error'}
  <PageState kind="error" message={loadError} />
{:else if phase === 'loading' || !room}
  <PageState kind="loading" message="Loading the room" shape="rows" />
{:else if !waiting && !(room.state === 'running' && !room.you.player)}
  <PageState kind="missing" message="This battle has ended." parent={{ href: '/battles', label: 'Back to Battles' }} />
{:else}
  <section class="room" aria-labelledby="code-label">
    <p id="code-label" class="label">Room code</p>
    <p class="code mono">{room.code}</p>
    <div class="action-row">
      <button type="button" class="btn btn-secondary" onclick={() => void copy(room!.code, 'Copied the room code')}><Icon name="copy" /> Copy code</button>
      <button type="button" class="btn btn-secondary" onclick={() => void copy(link, 'Copied the invite link')}><Icon name="copy" /> Copy link</button>
    </div>

    {#if editing && pool}
      <RoomForm
        {pool}
        value={{ topics: room.topics, difficulty: room.difficulty, problems: room.problem_count, minutes: room.minutes, rated: room.rated }}
        submitLabel="Save settings"
        {busy}
        {error}
        {fields}
        onsubmit={save}
        oncancel={() => ((editing = false), (error = ''))}
      />
    {:else}
      <p class="settings">{settingsLine(room, names)}</p>
      <p class="muted">Problems stay hidden until the host starts.</p>
      {#if host && joined && waiting}
        <p><button type="button" class="btn btn-secondary" disabled={pool === null} onclick={() => (editing = true)}>Change settings</button></p>
      {/if}
    {/if}

    <h2 class="players-title">Players</h2>
    <p class="count" aria-live="polite"><span class="mono">{players.length}</span> of <span class="mono">{room.players_max}</span> players{#if full}. The room is full.{/if}</p>
    <ul class="players">
      {#each players as p (p.name + (p.battle_name ?? ''))}
        <li>
          <span class="who">{p.name}{#if p.battle_name} <span class="muted">({p.battle_name})</span>{/if}</span>
          {#if p.host}<span class="tag">host</span>{/if}
          {#if p.me}<span class="tag">you</span>{/if}
        </li>
      {/each}
    </ul>

    {#if !editing}
      {#if error}<div class="banner banner-error msg" role="alert"><p>{error}</p></div>{/if}
      <div class="action-row buttons">
        {#if joined}
          {#if host}<button type="button" class="btn btn-primary" aria-disabled={busy ? 'true' : undefined} onclick={() => !busy && void start()}>Start battle</button>{/if}
          <button type="button" class="btn btn-secondary" aria-disabled={busy ? 'true' : undefined} onclick={() => !busy && void leave()}>Leave room</button>
        {:else}
          <button type="button" class="btn btn-primary" aria-disabled={busy || full ? 'true' : undefined} onclick={() => !busy && !full && void join()}>Join room</button>
        {/if}
      </div>
      <p class="muted small">{host ? 'Only you can start the battle.' : 'Only the host can start the battle.'} A room that does not start within 30 minutes closes.</p>
    {/if}
  </section>
{/if}

<style>
  .room {
    display: grid;
    gap: var(--space-3);
    max-width: var(--measure-form);
    margin-top: var(--space-5);
  }

  .label {
    color: var(--ink-muted);
    font-size: var(--fs-0);
  }

  .code {
    font-size: var(--fs-6);
    line-height: 1.1;
    letter-spacing: 0.12em;
    overflow-wrap: anywhere;
  }

  .settings {
    margin-top: var(--space-2);
    font-weight: 500;
  }

  .players-title {
    margin-top: var(--space-4);
    font-size: var(--fs-2);
  }

  .players {
    display: grid;
    margin: 0;
    padding: 0;
    list-style: none;
    border-top: var(--rule) solid var(--line);
  }

  .players li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-1) var(--space-3);
    padding-block: var(--space-2);
    border-bottom: var(--rule) solid var(--line);
  }

  .who {
    min-width: 0;
    overflow-wrap: anywhere;
  }

  .tag {
    color: var(--ink-muted);
    font-size: var(--fs-0);
  }

  .buttons {
    margin-top: var(--space-3);
  }

  .msg {
    max-width: var(--measure-narrow);
  }
</style>
