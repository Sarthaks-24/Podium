<!--
  BattlePlay: /battles/play/:code, the battle screen (stage J3). The shared
  workspace shows the open problem (its base is the room's problem route,
  its draft mirror is `battle:<room id>:<position>`), and above it the
  battle bar holds the problem buttons, the clock to `ends_at`, Scores, Give
  up and, for the host, End battle. Scores opens the live table in a panel;
  its summary line says your place. The room comes from watchRoom (live.ts);
  the table comes from the `battle_room` event, and until it arrives the
  players of the room are listed with nothing solved. After Give up the
  editor is read-only and Run and Submit are off with a sentence that says
  why; the player keeps watching. When the room ends, everyone moves to the
  results at /battles/:id/results. A host end is unrated, and the End
  battle question says so. Props: `code`.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import ConfirmDialog from '../../components/ConfirmDialog.svelte';
  import ContestClock from '../../components/ContestClock.svelte';
  import Dialog from '../../components/Dialog.svelte';
  import PageHeader from '../../components/PageHeader.svelte';
  import PageState from '../../components/PageState.svelte';
  import Workspace from '../../components/Workspace.svelte';
  import { ApiError, NETWORK_MESSAGE, errorText } from '../../lib/api';
  import { setTitle } from '../../lib/head';
  import { navigate } from '../../lib/router.svelte';
  import { routeTitle } from '../../lib/routing';
  import { LiveSubscription } from '../../lib/stream';
  import { showToast } from '../../lib/toast.svelte';
  import { battlesAreOff, endBattle, getRoom, giveUp, normaliseCode, roomPath, type LiveRow, type Room } from './api';
  import BattleBar, { type BarProblem } from './BattleBar.svelte';
  import { watchRoom } from './live';
  import { fallbackTable, standings, summaryLine } from './play';
  import ScoreTable from './ScoreTable.svelte';
  import { BATTLE_WIRE } from './wire';

  let { code: raw }: { code: string } = $props();
  // svelte-ignore state_referenced_locally
  const code = normaliseCode(raw);

  let room = $state<Room | null>(null);
  let table = $state<LiveRow[] | null>(null);
  let phase = $state<'loading' | 'ready' | 'gone' | 'off' | 'error'>('loading');
  let loadError = $state('');
  let position = $state(1);
  let scoresOpen = $state(false);
  let confirm = $state<'giveup' | 'end' | null>(null);
  let busy = $state(false);
  let asked = $state('');
  let timeUp = $state(false);
  let lastId = 0;

  const problems = $derived(room?.problems ?? []);
  const positions = $derived(problems.map((p) => p.position));
  const titles = $derived(Object.fromEntries(problems.map((p) => [p.position, p.title])));
  const myName = $derived(room?.players.find((p) => p.me)?.name ?? '');
  const list = $derived(room ? standings(table ?? fallbackTable(room), positions, myName) : []);
  const summary = $derived(summaryLine(list, positions.length));
  const mine = $derived(list.find((s) => s.me));
  const gaveUp = $derived(room?.you.gave_up === true);
  const host = $derived(room?.you.host === true);
  const current = $derived(problems.find((p) => p.position === position) ?? problems[0]);

  const barProblems = $derived<BarProblem[]>(
    problems.map((p) => {
      const c = mine?.cells.find((x) => x.position === p.position);
      const state = c?.solved ? 'solved' : c?.pending ? 'judging' : c && c.wrong > 0 ? 'tried' : 'none';
      return { position: p.position, title: p.title, state };
    }),
  );

  const locked = $derived(
    gaveUp ? 'You gave up this battle, so Run and Submit are off. You can still read the problems.' : timeUp ? 'Time is up. Run and Submit are off.' : '',
  );

  function accept(r: Room) {
    lastId = r.id;
    if (r.state === 'ended') {
      navigate(`/battles/${r.id}/results`, { replace: true });
      return;
    }
    if (r.state !== 'running') {
      if (r.state === 'waiting') navigate(roomPath(r), { replace: true });
      else phase = 'gone';
      return;
    }
    room = r;
    phase = 'ready';
    if (!r.problems.some((p) => p.position === position)) position = r.problems[0]?.position ?? 1;
  }

  async function failed(e: unknown) {
    if (e instanceof ApiError && e.status === 404) {
      // The room's code is free once it ended, so its address answers 404: go to the results.
      if (lastId > 0) navigate(`/battles/${lastId}/results`, { replace: true });
      else phase = (await battlesAreOff()) ? 'off' : 'gone';
    } else if (room === null) {
      phase = 'error';
      loadError = e instanceof ApiError && e.code === 'network' ? NETWORK_MESSAGE : errorText(e);
    }
  }

  async function reload() {
    try {
      accept(await getRoom(code));
    } catch (e) {
      await failed(e);
    }
  }

  // After the time is up the sweep ends the room within 10 s; ask until it has.
  let upTimer: ReturnType<typeof setInterval> | undefined;
  function expired() {
    timeUp = true;
    clearInterval(upTimer);
    upTimer = setInterval(() => void reload(), 3000);
  }

  async function confirmed() {
    const which = confirm;
    if (!which) return;
    busy = true;
    asked = '';
    try {
      accept(which === 'giveup' ? await giveUp(code) : await endBattle(code));
      confirm = null;
      if (which === 'giveup') showToast('You gave up. You can keep watching the scores.');
    } catch (e) {
      asked = errorText(e);
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    setTitle(routeTitle('battle-play'));
    const stop = watchRoom(code, { room: accept, error: (e) => void failed(e) });
    const sub = new LiveSubscription({
      events: ['battle_room'],
      onEvent: (_type, data) => {
        const d = data as { room?: Room; table?: LiveRow[] } | null;
        if (!d?.room || d.room.code !== code) return;
        if (Array.isArray(d.table)) table = d.table;
        accept(d.room);
      },
      onReconnect: () => void reload(),
      poll: () => reload(),
    });
    sub.start();
    return () => {
      stop();
      sub.stop();
      clearInterval(upTimer);
    };
  });
</script>

{#snippet clockSnippet()}
  {#if room?.ends_at}<ContestClock endsAt={room.ends_at} compact onexpire={expired} />{/if}
{/snippet}

{#snippet barSnippet(layout: string)}
  {#if room}
    <BattleBar
      {layout}
      {code}
      problems={barProblems}
      current={current?.position ?? 1}
      onpick={(p) => (position = p)}
      clock={clockSnippet}
      onscores={() => (scoresOpen = true)}
      ongiveup={gaveUp ? undefined : () => (confirm = 'giveup')}
      onend={host ? () => (confirm = 'end') : undefined}
    />
  {/if}
{/snippet}

{#if phase !== 'ready' || !room || !current}
  <PageHeader title="Battle" back={{ href: '/battles', label: 'Battles' }} />
  {#if phase === 'loading'}
    <PageState kind="loading" message="Loading the battle" />
  {:else if phase === 'off'}
    <p class="note">Battles are off right now.</p>
  {:else if phase === 'error'}
    <PageState kind="error" message={loadError} onretry={reload} />
  {:else}
    <PageState kind="missing" message="This battle is not open to you. It may be over, or you are not in it." parent={{ href: '/battles', label: 'Go to battles.' }} />
  {/if}
{:else}
  {#key `${room.id}:${current.position}`}
    <Workspace
      base="/api/battles/rooms/{encodeURIComponent(code)}/problems/{current.position}"
      mirrorId="battle:{room.id}:{current.position}"
      backHref="/battles"
      backLabel="Battles"
      label="Problem {current.position}"
      context="Room {code}"
      {locked}
      readonly={locked !== ''}
      wire={BATTLE_WIRE}
      rail={barSnippet}
    />
  {/key}
  <Dialog open={scoresOpen} onclose={() => (scoresOpen = false)} title="Scores" kind="sheet">
    {#if scoresOpen}<ScoreTable {list} {positions} {titles} {summary} />{/if}
  </Dialog>
  <ConfirmDialog
    open={confirm === 'giveup'}
    title="Give up the battle?"
    body="Run and Submit stop for you, and this can't be undone. Problems you solved keep their times, and you can keep watching the scores."
    confirmLabel="Give up"
    danger
    {busy}
    error={asked}
    onconfirm={confirmed}
    oncancel={() => ((confirm = null), (asked = ''))}
  />
  <ConfirmDialog
    open={confirm === 'end'}
    title="End battle?"
    body="The battle ends for everyone now. A battle the host ends early is unrated, so no rating changes."
    confirmLabel="End battle"
    danger
    {busy}
    error={asked}
    onconfirm={confirmed}
    oncancel={() => ((confirm = null), (asked = ''))}
  />
{/if}

<style>
  .note {
    max-width: var(--measure-narrow);
    margin-top: var(--space-4);
  }
</style>
