<!--
  ContestPage: one contest for a student, at /contests/{slug} and
  /contests/{slug}/problems/{label}, following the student's own phase on
  the server's clock (lib/contests.ts studentPhase). Before the start it
  shows the countdown, three facts, any exam options that are on and the
  honour code with "I agree, start the contest", all in the first screen
  at 375 px, so nothing blocks silently. During the student's window it
  mounts the shared Workspace with the problem rail, the clock, Standings
  and Messages; unread announcements and answers show in a quiet banner,
  and a changed statement reloads without touching the editor. After it
  the place is the lead figure, then one list of problems with the
  student's submissions, the editorial and practice when the organisers
  left it open. An organiser in Student view gets the problems and the
  board as students see them, with no honour code and no start button.
-->
<script lang="ts">
  import Badge from '../components/Badge.svelte';
  import ConfirmDialog from '../components/ConfirmDialog.svelte';
  import ContactLine from '../components/ContactLine.svelte';
  import Dialog from '../components/Dialog.svelte';
  import MonoDigits from '../components/MonoDigits.svelte';
  import PageState from '../components/PageState.svelte';
  import PlaceFigure from '../components/PlaceFigure.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { onDestroy, onMount, tick, untrack } from 'svelte';
  import ContestBanner from '../components/ContestBanner.svelte';
  import ContestClock from '../components/ContestClock.svelte';
  import Markdown from '../components/Markdown.svelte';
  import MessagesDialog from '../components/MessagesDialog.svelte';
  import MessageList from '../components/MessageList.svelte';
  import ProblemRail from '../components/ProblemRail.svelte';
  import StreamNotice from '../components/StreamNotice.svelte';
  import SubmissionList from '../components/SubmissionList.svelte';
  import Workspace from '../components/Workspace.svelte';
  import { ApiError, errorText, getJSON, sendJSON, PAGE_ERROR_MESSAGE, isSignedOut } from '../lib/api';
  import { loader } from '../lib/loader.svelte';
  import { serverClock } from '../lib/clock';
  import {
    CONTEST_EVENTS,
    bannerItems,
    examLine,
    examRules,
    markMessagesRead,
    messagesReadAt,
    formatCountdown,
    formatSpan,
    isForContest,
    lengthText,
    organisedByText,
    RECORDED_SENTENCE,
    allowedLanguages,
    rulesSentences,
    startLine,
    studentPhase,
    studentState,
    studentStateWord,
    type Clarification,
    type Contest,
  } from '../lib/contests';
  import { polite } from '../lib/announce.svelte';
  import { keepHeadingFocus } from '../lib/focus';
  import { jitter } from '../lib/jitter';
  import { formatDateTime, formatDayTime, scoreParts } from '../lib/format';
  import { banMessage } from '../lib/bans';
  import { setTitle } from '../lib/head';
  import { routeTitle } from '../lib/routing';
  import { navigate } from '../lib/router.svelte';
  import { adjacentLabel, isPlainKey, isTypingTarget } from '../lib/shortcuts';
  import { shell } from '../lib/shell.svelte';
  import { session } from '../lib/session.svelte';
  import { placeFigure, placeSentence, type Standings } from '../lib/standings';
  import { LiveSubscription, type StreamMode } from '../lib/stream';
  import { refreshTicker, ticker, useTicker } from '../lib/ticker.svelte';
  import { type Submission, type Workspace as WorkspaceData } from '../lib/workspace';

  let { slug, label = '' }: { slug: string; label?: string } = $props();

  let contest = $state.raw<Contest | null>(null);

  let startBusy = $state(false);
  let startError = $state('');
  let messagesOpen = $state(false);
  // During the contest the board opens over the editor; Escape closes it and the problem stays.
  let standingsOpen = $state(false);
  // Leave asks while the contest is live; the code is saved and the clock keeps running.
  let leaveOpen = $state(false);
  // Finish exam asks before permanently ending an exam attempt early.
  let finishOpen = $state(false);
  let finishBusy = $state(false);
  let finishError = $state('');
  /** Problems whose statement changed since the student last opened them: a dot on the letter. */
  let changed = $state.raw<Set<string>>(new Set());
  let dismissed = $state<Set<string>>(new Set());
  /** The last time the student read this contest's messages on this device. */
  let lastRead = $state(0);
  let otherTab = $state(false);
  let sessionNoticeHidden = $state(false);
  let streamMode = $state<StreamMode>('connecting');
  let timeUp = $state(false);
  /** Whether the page is in full screen, for the exam option's line. */
  let fullscreen = $state(false);
  /** The exam layer, fetched only for an exam contest so the first load stays small (G3). */
  let ExamLayer = $state.raw<typeof import('../components/ExamCover.svelte').default | null>(null);
  /** SEB panels and Standings view, fetched only when opened so the student first load stays within budget. */
  let SEBRunLayer = $state.raw<typeof import('../components/SEBRunPanel.svelte').default | null>(null);
  let SEBExitLayer = $state.raw<typeof import('../components/SEBExitPanel.svelte').default | null>(null);
  let StandingsLayer = $state.raw<typeof import('../components/StandingsView.svelte').default | null>(null);
  /** Raised when the open problem moved to a new revision, so its statement reloads. */
  let statementKey = $state(0);
  /** Raised when staff let this student back into an exam that ended early. */
  let letBackKey = $state(0);
  /** Local timestamp when the current contest snapshot request started. */
  let contestLoadedAt = $state(0);
  /** Exits left reported by ExamLayer for the in-workspace banner slot. */
  let examLeft = $state<number | null>(null);
  /** Whether ExamLayer hides the statement from the DOM (D7). Null until the first check completes. */
  let examHideStatement = $state<boolean | null>(null);

  // After the end: the student's place and their submissions per problem.
  let standings = $state.raw<Standings | null>(null);
  let history = $state<Record<string, Submission[] | 'loading' | 'error'>>({});
  /** The problem whose disclosure opens first: the one with the newest submission. */
  let latestLabel = $state('');

  const api = $derived(`/api/contests/${encodeURIComponent(slug)}`);
  const phase = $derived(contest ? studentPhase(contest, ticker.now) : null);
  const problems = $derived(contest?.problems ?? []);
  // Without a letter in the address, the problem open last on this device, else A.
  const lastKey = $derived(`podium-last-problem:${slug}`);
  const lastOpen = $derived.by(() => {
    try {
      return localStorage.getItem(lastKey) ?? '';
    } catch {
      return '';
    }
  });
  const current = $derived(
    label !== '' ? label : problems.some((p) => p.label === lastOpen) ? lastOpen : (problems[0]?.label ?? ''),
  );
  $effect(() => {
    if (!showWorkspace || current === '') return;
    try {
      localStorage.setItem(lastKey, current);
    } catch {
      // Opens on A next time.
    }
  });
  const currentProblem = $derived(problems.find((p) => p.label === current) ?? null);
  const readonlyView = $derived(session.user?.role === 'organiser' && contest?.organiser === false);
  // The run password panel shows in the normal browser on a SEB contest the student must sit in SEB (V300-75, V300-94).
  const needsSEBRun = $derived(
    contest?.seb_required === true &&
      contest.seb_waived !== true &&
      contest.organiser !== true &&
      session.user?.seb_contest_id !== contest.id,
  );
  const inSEBSession = $derived(typeof session.user?.seb_contest_id === 'number' && session.user.seb_contest_id > 0);
  const inSEBExam = $derived(
    contest?.seb_required === true &&
      contest.organiser !== true &&
      session.user?.seb_contest_id === contest.id,
  );
  const initialHideStatement = $derived(
    !!contest?.rules.exam_mode && phase === 'during' && contest?.my_exam?.exempt !== true && !inSEBExam && contest?.panel_mode === 'cover',
  );
  const hideStatement = $derived(
    phase === 'during' && !!contest?.rules.exam_mode && (examHideStatement ?? initialHideStatement),
  );
  const practice = $derived(contest?.state === 'practice');
  const banner = $derived(contest ? bannerItems(contest, dismissed, lastRead) : []);
  /** An organiser here is in Student view: no honour code, no start, the problems open as they are. */
  const sebScreen = $derived.by(() => {
    if (!contest || !phase || (!needsSEBRun && !inSEBExam)) return null;
    const over = phase === 'after' || contest.my_exam?.ended === true;
    if (inSEBExam) return over ? 'seb-exit' : phase === 'during' ? 'seb-exam' : 'seb-start';
    if (over) return 'browser-done';
    return phase === 'during' ? 'browser-rejoin' : 'browser-start';
  });
  // No Leave button in exam mode or SEB mode while running, or anywhere inside SEB (V300-90).
  const hideLeave = $derived(!contest?.organiser && (inSEBExam || (phase === 'during' && (contest?.rules.exam_mode === true || contest?.seb_required === true))));
  const canFinishExam = $derived(
    !contest?.organiser && phase === 'during' && contest?.rules.exam_mode === true && !contest?.my_exam?.ended,
  );
  const preview = $derived(readonlyView || (contest?.organiser === true && phase !== null && phase !== 'during' && phase !== 'after'));
  const showWorkspace = $derived(
    !readonlyView &&
      contest !== null &&
      currentProblem !== null &&
      sebScreen !== 'browser-start' &&
      sebScreen !== 'browser-rejoin' &&
      sebScreen !== 'seb-start' &&
      sebScreen !== 'seb-exit' &&
      !(sebScreen === 'browser-done' && phase === 'during') &&
      (phase === 'during' || ((phase === 'after' || preview) && label !== '')),
  );
  const totalScore = $derived(problems.reduce((n, p) => n + (p.my_score ?? 0), 0));
  const totalMax = $derived(problems.reduce((n, p) => n + p.max_score, 0));
  const secondSession = $derived(!sessionNoticeHidden && (otherTab || contest?.second_session === true));
  const exam = $derived(contest && !contest.organiser ? contest.rules : null);
  const examText = $derived(examLine(exam));
  let prevExamEnded = false;
  $effect(() => {
    if (!exam?.exam_mode || phase !== 'during' || ExamLayer) return;
    let alive = true;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    const loadLayer = () => {
      void import('../components/ExamCover.svelte').then(
        (m) => {
          if (alive) ExamLayer = m.default;
        },
        () => {
          if (alive) retryTimer = setTimeout(loadLayer, 2000);
        },
      );
    };
    loadLayer();
    return () => {
      alive = false;
      clearTimeout(retryTimer);
    };
  });
  $effect(() => {
    if (!needsSEBRun || SEBRunLayer) return;
    let alive = true;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    const loadPanel = () => {
      void import('../components/SEBRunPanel.svelte').then(
        (m) => {
          if (alive) SEBRunLayer = m.default;
        },
        () => {
          if (alive) retryTimer = setTimeout(loadPanel, 2000);
        },
      );
    };
    loadPanel();
    return () => {
      alive = false;
      clearTimeout(retryTimer);
    };
  });
  $effect(() => {
    if (sebScreen !== 'seb-exit' || SEBExitLayer) return;
    let alive = true;
    let retryTimer: ReturnType<typeof setTimeout> | undefined;
    const loadPanel = () => {
      void import('../components/SEBExitPanel.svelte').then(
        (m) => {
          if (alive) SEBExitLayer = m.default;
        },
        () => {
          if (alive) retryTimer = setTimeout(loadPanel, 2000);
        },
      );
    };
    loadPanel();
    return () => {
      alive = false;
      clearTimeout(retryTimer);
    };
  });
  $effect(() => {
    if (!standingsOpen || StandingsLayer) return;
    let alive = true;
    void import('../components/StandingsView.svelte').then(
      (m) => {
        if (alive) StandingsLayer = m.default;
      },
      () => undefined,
    );
    return () => {
      alive = false;
    };
  });
  const startNow = $derived(contest ? startLine(contest, ticker.now) : { kind: 'before' as const, ms: 0 });
  const used = $derived(
    contest && currentProblem && phase === 'during'
      ? { count: currentProblem.my_submission_count ?? 0, max: contest.rules.unlimited_submissions ? null : contest.rules.max_per_problem }
      : null,
  );

  $effect(() => {
    const open = current;
    if (changed.has(open)) changed = new Set([...changed].filter((l) => l !== open));
  });

  $effect(() => {
    shell.workspace = showWorkspace;
    // Help lists the rules first while a problem is open.
    shell.rules = contest && phase !== 'after' ? [...rulesSentences(contest), RECORDED_SENTENCE] : null;
  });

  function dismissKey(): string {
    return `podium-banner-dismissed:${slug}`;
  }

  function readDismissed(): Set<string> {
    try {
      const raw = sessionStorage.getItem(dismissKey());
      const list: unknown = raw ? JSON.parse(raw) : [];
      return new Set(Array.isArray(list) ? list.filter((x): x is string => typeof x === 'string') : []);
    } catch {
      return new Set();
    }
  }

  function dismiss(key: string) {
    // Dismissing the last waiting message counts as reading them all.
    const waiting = banner.filter((i) => i.key !== key);
    if (banner.some((i) => i.key === key) && waiting.length === 0) lastRead = markMessagesRead(slug, Math.max(...banner.map((i) => i.at)));
    const next = new Set([...dismissed, key]);
    dismissed = next;
    try {
      sessionStorage.setItem(dismissKey(), JSON.stringify([...next]));
    } catch {
      // Dismissed for this page only.
    }
  }

  /** "Dismiss all": every message in the strip counts as read. */
  function dismissAll() {
    if (banner.length === 0) return;
    lastRead = markMessagesRead(slug, Math.max(...banner.map((i) => i.at)));
    const next = new Set([...dismissed, ...banner.map((i) => i.key)]);
    dismissed = next;
    try {
      sessionStorage.setItem(dismissKey(), JSON.stringify([...next]));
    } catch {
      // Dismissed for this page only.
    }
  }

  function openMessages() {
    // Opening the messages counts as reading everything the page has loaded.
    lastRead = markMessagesRead(slug, Math.max(contest?.server_now ?? 0, ...banner.map((i) => i.at)));
    messagesOpen = true;
  }

  const page = loader(
    async () => {
      const sent = Date.now();
      const data = await getJSON<Contest>(api);
      serverClock.observe(data.server_now, sent, Date.now());
      return { data, sent };
    },
    ({ data, sent }) => {
      refreshTicker();
      const restore = keepHeadingFocus();
      const nextEnded = data.my_exam?.ended === true;
      if (prevExamEnded && !nextEnded) letBackKey++;
      prevExamEnded = nextEnded;
      contest = data;
      contestLoadedAt = sent;
      setTitle(data.title);
      void restore();
    },
  );

  async function load(quiet = false) {
    await page.load({ quiet });
    if (!page.live || page.state === 'ready' || page.state === 'loading') return;
    setTitle(page.state === 'missing' ? 'Contest not found' : routeTitle('contest'));
  }

  // Refetches are coalesced: a burst of events costs one request.
  let refetchTimer: ReturnType<typeof setTimeout> | undefined;
  function refetchSoon(ms = 400, broadcast = false) {
    clearTimeout(refetchTimer);
    refetchTimer = setTimeout(() => void load(true), ms + (broadcast ? jitter(3000) : 0));
  }

  function onEvent(type: string, data: unknown) {
    if (!contest) return;
    if (type === 'submission') {
      const s = data as Partial<Submission>;
      // Exam submissions finish as "submitted"; the rail then marks the problem.
      if (s && (s.state === 'done' || s.state === 'error' || s.state === 'submitted')) refetchSoon();
      return;
    }
    if (!isForContest(data, contest)) return;
    if (type === 'statement') {
      const ev = data as { label?: string; statement_changed?: boolean };
      if (ev.label === current) statementKey++;
      else if (ev.label && ev.statement_changed) changed = new Set([...changed, ev.label]);
      if (ev.statement_changed) polite(`The statement of problem ${ev.label} was updated.`);
      refetchSoon(0, true);
      return;
    }
    if (type === 'contest' && (data as { exam_let_back?: boolean }).exam_let_back) {
      prevExamEnded = false;
      letBackKey++;
    }
    if (type === 'seb_waiver') {
      refetchSoon(0, (data as { scope?: string }).scope === 'contest');
      return;
    }
    if (type === 'announcement' || type === 'clarification' || type === 'contest') refetchSoon(type === 'contest' ? 0 : 400, true);
  }

  async function start() {
    startError = '';
    startBusy = true;
    // Asked for in the click itself, which the browser requires; a refusal leaves the contest as it is.
    // Inside SEB, SEB is already a kiosk without browser full screen (DR-1).
    if (exam?.full_screen && !inSEBExam) enterFullscreen();
    try {
      const sent = Date.now();
      const data = await sendJSON<Contest>('POST', `${api}/start`, { accept_honour: true });
      if (!page.live) return;
      if (data && typeof data === 'object' && 'slug' in data) {
        serverClock.observe(data.server_now, sent, Date.now());
        refreshTicker();
        contest = { ...data, accepted: data.accepted ?? true };
      } else {
        await load(true);
      }
    } catch (e) {
      if (isSignedOut(e)) return;
      startError = e instanceof ApiError ? (e.fields.accept_honour ?? e.message) : PAGE_ERROR_MESSAGE;
    } finally {
      startBusy = false;
    }
  }

  function enterFullscreen() {
    try {
      void document.documentElement.requestFullscreen?.()?.catch(() => undefined);
    } catch {
      // The browser refused; the line above the title offers it again.
    }
  }

  function onAsked(c: Clarification | null) {
    if (c && contest) contest = { ...contest, my_clarifications: [c, ...(contest.my_clarifications ?? [])] };
    else refetchSoon(0);
  }

  // A phase change (the start arriving, the window closing) reloads the contest.
  let lastPhase: string | null = null;
  $effect(() => {
    const p = phase;
    if (p === null) return;
    if (lastPhase !== null && lastPhase !== p) untrack(() => refetchSoon(0));
    // The clock ran out on this page: say so on the page that replaces the workspace.
    // Focus goes to the new page's h1; the workspace under it is being replaced.
    if (lastPhase === 'during' && p === 'after') {
      timeUp = true;
      void tick().then(() => document.querySelector<HTMLElement>('main h1')?.focus());
    }
    // The start arrived while the student waited on this page.
    if (lastPhase === 'upcoming' && p === 'ready') polite('The contest has started. You can start now.');
    lastPhase = p;
  });

  // Outside the workspace this page keeps its own stream for contest events.
  let stream: LiveSubscription | null = null;
  $effect(() => {
    const needStream = page.state === 'ready' && !showWorkspace;
    untrack(() => {
      if (needStream && !stream) {
        stream = new LiveSubscription({
          events: ['submission', ...CONTEST_EVENTS],
          onEvent,
          onReconnect: () => refetchSoon(0, true),
          poll: () => void load(true),
          onMode: (m) => (streamMode = m),
        });
        stream.start();
      } else if (!needStream && stream) {
        stream.stop();
        stream = null;
      }
    });
  });

  // After the end: where the student finished, if the board is open to them.
  $effect(() => {
    if (phase !== 'after' || label !== '' || inSEBExam) return;
    untrack(async () => {
      try {
        standings = await getJSON<Standings>(`${api}/standings`);
      } catch {
        standings = null;
      }
    });
  });

  async function loadHistory(l: string) {
    if (history[l] && history[l] !== 'error') return;
    history[l] = 'loading';
    try {
      const ws = await getJSON<WorkspaceData>(`${api}/problems/${encodeURIComponent(l)}`);
      history[l] = ws.submissions ?? [];
    } catch {
      history[l] = 'error';
    }
  }

  // After the end: load the submissions of every problem the student tried
  // and open the one with the newest submission.
  $effect(() => {
    if (phase !== 'after' || label !== '' || inSEBExam) return;
    const tried = problems.filter((p) => (p.my_submission_count ?? 0) > 0).map((p) => p.label);
    untrack(async () => {
      await Promise.all(tried.map((l) => loadHistory(l)));
      let best = { label: '', at: -1 };
      for (const l of tried) {
        const h = history[l];
        const at = Array.isArray(h) ? Math.max(-1, ...h.map((s) => s.created_at)) : -1;
        if (at > best.at) best = { label: l, at };
      }
      latestLabel = best.label;
    });
  });

  function onToggle(event: Event, l: string) {
    if ((event.currentTarget as HTMLDetailsElement).open) void loadHistory(l);
  }

  async function finishExam() {
    if (finishBusy) return;
    finishBusy = true;
    finishError = '';
    try {
      await sendJSON<{ ended: boolean; finished: boolean }>('POST', `${api}/exam/finish`);
      finishOpen = false;
      await load();
    } catch (err) {
      finishError = errorText(err);
    } finally {
      finishBusy = false;
    }
  }

  // "[" and "]" open the previous and next problem, unless the student is
  // typing (both are everyday characters in code) or a dialog is open.
  function onKeydown(event: KeyboardEvent) {
    if (!showWorkspace || event.defaultPrevented || !isPlainKey(event)) return;
    if (event.key !== '[' && event.key !== ']') return;
    if (isTypingTarget(event.target) || document.querySelector('dialog[open], [role="alertdialog"]')) return;
    const next = adjacentLabel(
      problems.map((p) => p.label),
      current,
      event.key === '[' ? -1 : 1,
    );
    if (next === null) return;
    event.preventDefault();
    navigate(`/contests/${encodeURIComponent(slug)}/problems/${encodeURIComponent(next)}`);
  }

  // A second tab with this contest open on this device.
  let channel: BroadcastChannel | null = null;

  onMount(() => {
    dismissed = readDismissed();
    lastRead = messagesReadAt(slug);
    // Load the Markdown renderer now, so the rules never flash as raw text.
    import('../lib/markdown').catch(() => undefined);
    void load();
    const stopTicker = useTicker();
    const onFullscreen = () => (fullscreen = !!document.fullscreenElement);
    onFullscreen();
    document.addEventListener('fullscreenchange', onFullscreen);
    const onVisible = () => {
      if (document.visibilityState === 'visible' && needsSEBRun) refetchSoon(0);
    };
    document.addEventListener('visibilitychange', onVisible);
    if (typeof BroadcastChannel !== 'undefined') {
      try {
        channel = new BroadcastChannel(`podium-contest:${slug}`);
        channel.onmessage = (ev) => {
          if (ev.data === 'hello') channel?.postMessage('here');
          if (ev.data === 'hello' || ev.data === 'here') otherTab = true;
        };
        channel.postMessage('hello');
      } catch {
        channel = null;
      }
    }
    return () => {
      stopTicker();
      document.removeEventListener('fullscreenchange', onFullscreen);
      document.removeEventListener('visibilitychange', onVisible);
    };
  });

  onDestroy(() => {
    page.stop();
    clearTimeout(refetchTimer);
    stream?.stop();
    channel?.close();
    shell.workspace = false;
    shell.rules = null;
  });
</script>

<svelte:window onkeydown={onKeydown} />

{#snippet clockSnippet(compact: boolean)}
  {#if contest?.my_window}
    <ContestClock
      endsAt={contest.my_window.ends_at}
      {compact}
      onexpire={() => {
        timeUp = true;
        refetchSoon(0, true);
      }}
    />
  {/if}
{/snippet}

{#snippet bannerSnippet()}
  {#if secondSession}
    <div class="banner session-notice" role="status">
      <p>
        {otherTab
          ? 'This contest is also open in another tab or window on this device. Keep to one, so your code stays in one place.'
          : 'Your account is in this contest from another session as well. Organisers can see both sessions.'}
      </p>
      <button type="button" class="btn btn-quiet" onclick={() => (sessionNoticeHidden = true)}>Dismiss</button>
    </div>
  {/if}
  {#if phase === 'during' && exam?.full_screen && !exam.exam_mode && !inSEBExam && !fullscreen}
    <div class="banner session-notice" role="status">
      <p>This contest counts each time you leave full screen.</p>
      <button type="button" class="btn btn-secondary" onclick={enterFullscreen}>Return to full screen</button>
    </div>
  {/if}
  {#if phase === 'during' && exam?.exam_mode && examLeft !== null}
    <p class="banner session-notice" role="status">Exits left: {examLeft}</p>
  {/if}
  {#if phase === 'during'}
    <ContestBanner items={banner} ondismiss={dismiss} ondismissall={dismissAll} onopen={openMessages} />
  {/if}
{/snippet}

{#snippet railSnippet(layout: string)}
  <ProblemRail
    {problems}
    {slug}
    current={current}
    {layout}
    unread={banner.length}
    onmessages={openMessages}
    onhelp={() => (shell.help = true)}
    onstandings={phase === 'during' ? () => (standingsOpen = true) : undefined}
    clock={(layout === 'strip' || layout === 'bar') && phase === 'during' ? stripClock : undefined}
    contestTitle={contest?.title ?? ''}
    contact={contest?.contact_email ?? ''}
    {changed}
    onleave={phase === 'during' && !hideLeave ? () => (leaveOpen = true) : undefined}
    showLeave={!hideLeave}
    onfinish={canFinishExam
      ? () => {
          finishError = '';
          finishOpen = true;
        }
      : undefined}
  />
{/snippet}

{#snippet stripClock()}{@render clockSnippet(true)}{/snippet}

{#if page.state !== 'ready' || !contest}
  <PageHeader
    title={page.state === 'missing' ? 'Contest not found' : 'Contest'}
    back={inSEBSession ? undefined : { href: '/', label: 'Your contests' }}
  />
  {#if page.state === 'loading'}
    <PageState kind="loading" message="Loading the contest" />
  {:else if page.state === 'missing'}
    <PageState
      kind="missing"
      message="There is no contest at this address."
      parent={inSEBSession ? undefined : { href: '/', label: 'Go to your contests.' }}
    />
  {:else if page.state === 'forbidden'}
    <p class="lead">{page.error}</p>
  {:else if page.state === 'error'}
    <PageState kind="error" message={page.error} onretry={() => load()} />
  {/if}
{:else if contest.ban && !contest.organiser}
  <PageHeader title={contest.title} back={inSEBSession ? undefined : { href: '/', label: 'Your contests' }} />
  <PageState kind="forbidden" message={banMessage(contest.ban, contest.title)} />
  {#if inSEBExam || inSEBSession}
    <p class="muted">Ask room staff to close Safe Exam Browser.</p>
  {/if}
{:else if showWorkspace && currentProblem}
  {#if exam?.exam_mode && phase === 'during' && !ExamLayer}
    <p role="status">Loading the exam</p>
  {:else}
    {#if exam?.exam_mode && phase === 'during' && ExamLayer}
      <ExamLayer
        {api}
        {slug}
        {exam}
        initial={contest.my_exam ?? null}
        initialAt={contestLoadedAt}
        {fullscreen}
        panelMode={contest.panel_mode ?? 'off'}
        onreturn={enterFullscreen}
        onleft={(n) => (examLeft = n)}
        onhide={(h) => (examHideStatement = h)}
        letBack={letBackKey}
        inSEB={inSEBExam}
      />
    {/if}
    {#key `${current}:${phase}:${letBackKey}`}
    <Workspace
      base="{api}/problems/{encodeURIComponent(current)}"
      mirrorId="contest:{contest.id}:{current}"
      backHref={phase === 'during' ? '/' : `/contests/${encodeURIComponent(slug)}`}
      backLabel={phase === 'during' ? 'Your contests' : contest.title}
      contestHref="/contests/{encodeURIComponent(slug)}"
      contact={contest.contact_email ?? ''}
      label={current}
      context={contest.title}
      locked={phase === 'after' && !practice ? 'The contest has ended. Submissions are closed.' : ''}
      problemScore={{ score: currentProblem.my_score, max: currentProblem.max_score }}
      {used}
      minGapS={phase === 'during' ? contest.rules.min_gap_s : 0}
      {statementKey}
      exam={phase === 'during' ? exam : null}
      {hideStatement}
      extraEvents={CONTEST_EVENTS}
      onevent={onEvent}
      onresync={() => {
        statementKey++;
        refetchSoon(0);
      }}
      clock={phase === 'during' ? clockSnippet : undefined}
      note={phase === 'during'
        ? ''
        : preview
          ? 'Student view. Run and Submit work here, and nothing you submit counts.'
          : timeUp
          ? 'Time is up. Your submissions are saved.'
          : practice
            ? `Practice. Your contest score is still ${currentProblem.my_score ?? 0} of ${currentProblem.max_score}.`
            : 'The contest has ended. You can read the problem and your submissions.'}
      banner={bannerSnippet}
      rail={railSnippet}
    />
    {/key}
  {/if}
  <MessagesDialog
    open={messagesOpen}
    {contest}
    {current}
    canAsk={phase === 'during' || practice}
    onclose={() => (messagesOpen = false)}
    onasked={onAsked}
  />
  {#if !hideLeave}
    <ConfirmDialog
      open={leaveOpen}
      title="Leave the contest?"
      body="Your code is saved. The clock keeps running while you are away."
      confirmLabel="Leave"
      onconfirm={() => {
        leaveOpen = false;
        navigate('/');
      }}
      oncancel={() => (leaveOpen = false)}
    />
  {/if}
  {#if canFinishExam || finishOpen}
    <ConfirmDialog
      open={finishOpen}
      title="Finish the exam?"
      body={inSEBExam
        ? 'You cannot return or submit again. This opens the button to close Safe Exam Browser.'
        : 'You cannot return or submit again.'}
      confirmLabel="Finish exam"
      danger={true}
      busy={finishBusy}
      error={finishError}
      onconfirm={() => void finishExam()}
      oncancel={() => {
        if (!finishBusy) finishOpen = false;
      }}
    />
  {/if}
  <Dialog open={standingsOpen} onclose={() => (standingsOpen = false)} title="Standings" kind="sheet">
    {#if standingsOpen}
      {#if StandingsLayer}
        <StandingsLayer {slug} />
      {:else}
        <p class="muted" role="status">Loading standings</p>
      {/if}
    {/if}
  </Dialog>
{:else if preview}
  <!-- Student view for an organiser: the problems and the board as students see them, without the start page. -->
  <div class="page page-wide">
    <PageHeader title={contest.title} back={readonlyView ? { href: '/', label: 'Your contests' } : { href: contest.id ? `/admin/contests/${contest.id}/console` : '/admin/contests', label: 'Live view' }}>
      <p class="meta">
        <span><MonoDigits text={formatDateTime(contest.starts_at)} />, {lengthText(contest)}, {contest.problem_count}
          {contest.problem_count === 1 ? 'problem' : 'problems'}.</span>
        <span class="state-word" data-state={studentState(contest.state)}>{studentStateWord(contest.state)}</span>
      </p>
    </PageHeader>
    <div class="before">
      {#if organisedByText(contest.organised_by) !== ''}
        <p class="muted">Organisers: {organisedByText(contest.organised_by)}</p>
      {/if}
      <ContactLine email={contest.contact_email} class="muted" />
      <p class="lead preview-lead">
        {#if readonlyView}Read-only view: statements and standings as students see them. Starting the contest and submitting code are unavailable.{:else}Student view: the problems and the standings as students see them. Students also get the honour code and a start button, left out here.{/if}
      </p>
      <section class="section" aria-labelledby="preview-problems">
        <h2 id="preview-problems">Problems</h2>
        <ul class="preview-list">
          {#each problems as p (p.label)}
            {#if readonlyView}
              <li><h3>{p.label}. {p.title}</h3>{#if p.statement_md}<Markdown source={p.statement_md} />{/if}</li>
            {:else}
              <li>
                {#if p.deleted}
                  {p.label}. {p.title} <Badge text="Deleted problem" />
                {:else}
                  <a href="/contests/{encodeURIComponent(slug)}/problems/{encodeURIComponent(p.label)}">{p.label}. {p.title}</a>
                {/if}
              </li>
            {/if}
          {/each}
        </ul>
      </section>
      <p><a class="btn btn-secondary" href="/contests/{encodeURIComponent(slug)}/standings">Standings</a></p>
      {#if contest.description_md.trim() !== ''}
        <div class="description"><Markdown source={contest.description_md} /></div>
      {/if}
    </div>
  </div>
{:else if sebScreen === 'seb-exit'}
  <div class="page page-wide">
    <PageHeader title={contest.title} />
    <div class="before">
      <p class="lead" role="status">
        {#if contest.my_exam?.finished}
          You finished the exam. Your submissions are saved.
        {:else if contest.my_exam?.ended}
          Your exam has ended. Your submissions are saved.
        {:else if timeUp}
          Time is up. Your submissions are saved.
        {:else}
          The contest is over. Your submissions are saved.
        {/if}
      </p>
      {#if SEBExitLayer}
        <SEBExitLayer slug={contest.slug} />
      {:else}
        <p class="muted" role="status">Loading Safe Exam Browser exit</p>
      {/if}
      <ContactLine email={contest.contact_email} />
    </div>
  </div>
{:else if sebScreen === 'browser-rejoin'}
  <div class="page page-wide">
    <PageHeader title={contest.title} back={{ href: '/', label: 'Your contests' }}>
      <p class="meta">
        <span><MonoDigits text={formatDateTime(contest.starts_at)} />, {lengthText(contest)}, {contest.problem_count}
          {contest.problem_count === 1 ? 'problem' : 'problems'}.</span>
        <span class="state-word" data-state={studentState(contest.state)}>{studentStateWord(contest.state)}</span>
      </p>
    </PageHeader>
    <div class="before">
      {#if contest.my_window}
        <p class="countdown">
          <span class="count-lead">Ends in</span>
          <span class="mono figure" role="timer">{formatCountdown(contest.my_window.ends_at - ticker.now)}</span>
        </p>
      {/if}
      {#if SEBRunLayer}
        <SEBRunLayer slug={contest.slug} mode="rejoin" />
      {:else}
        <p class="muted" role="status">Checking Safe Exam Browser status</p>
      {/if}
      <ContactLine email={contest.contact_email} />
      <StreamNotice mode={streamMode} onresume={() => stream?.resume()} />
    </div>
  </div>
{:else if sebScreen === 'browser-done' && phase === 'during'}
  <div class="page page-wide">
    <PageHeader title={contest.title} back={{ href: '/', label: 'Your contests' }} />
    <div class="before">
      <section class="seb-done" aria-labelledby="seb-done-title">
        <h2 id="seb-done-title">Done</h2>
        <p>{contest.my_exam?.finished ? 'You finished the exam. Your submissions are saved. You can close this page.' : 'Your exam has ended. Your submissions are saved. You can close this page.'}</p>
        <p><a class="btn btn-secondary" href="/">Your contests</a></p>
      </section>
      <ContactLine email={contest.contact_email} />
      <StreamNotice mode={streamMode} onresume={() => stream?.resume()} />
    </div>
  </div>
{:else if phase === 'upcoming' || phase === 'ready'}
  <div class="page page-wide">
    <PageHeader title={contest.title} back={inSEBExam ? undefined : { href: '/', label: 'Your contests' }}>
      <p class="meta">
        <span><MonoDigits text={formatDateTime(contest.starts_at)} />, {lengthText(contest)}, {contest.problem_count}
          {contest.problem_count === 1 ? 'problem' : 'problems'}.</span>
        <span class="state-word" data-state={studentState(contest.state)}>{studentStateWord(contest.state)}</span>
      </p>
    </PageHeader>

    <!-- The countdown, three facts, the honour code and the button fit one screen; the full rules are in Help. -->
    <div class="before">
      {#if phase === 'upcoming' || startNow.kind === 'before'}
        <p class="countdown"><span class="count-lead">Starts in</span> <span class="mono figure" role="timer">{startNow.ms >= 86_400_000 ? formatSpan(startNow.ms) : formatCountdown(startNow.ms)}</span></p>
      {:else}
        <p class="countdown">
          <span class="count-lead">The contest started at <span class="mono">{formatDateTime(contest.starts_at).slice(-5)}</span> and your time is running. It ends in</span>
          <span class="mono figure" role="timer">{formatCountdown(startNow.ms)}</span>
        </p>
      {/if}

      <dl class="facts">
        <div><dt>Length</dt><dd>{lengthText(contest)}</dd></div>
        <div><dt>Languages</dt><dd>{allowedLanguages(contest.rules.languages).map((l) => l.label).join(', ')}</dd></div>
        <div><dt>Wait between submissions</dt><dd><MonoDigits text={`${contest.rules.min_gap_s} s`} /></dd></div>
        {#if contest.graded !== undefined}<div><dt>Points</dt><dd>{contest.graded ? 'Graded' : 'Ungraded'}</dd></div>{/if}
      </dl>
      {#if !contest.organiser}<p class="muted small">Organisers of this contest and admins can read the code you submit.</p>{/if}

      {#if needsSEBRun}
        {#if SEBRunLayer}
          <SEBRunLayer slug={contest.slug} mode="start" />
        {:else}
          <p class="muted" role="status">Checking Safe Exam Browser status</p>
        {/if}
      {:else}
        <section class="honour-panel" aria-labelledby="honour-title">
          <h2 id="honour-title">Honour code</h2>
          <div class="honour">
            <Markdown source={contest.honour_text.trim() !== '' ? contest.honour_text : 'Work alone, and do not share code or ideas until the contest ends.'} />
          </div>
          <div class="start">
            {#if exam?.exam_mode}
              <ul class="exam-rules" aria-label="Exam rules">
                {#each examRules(exam, contest.my_exam?.exempt === true || inSEBExam, contest.panel_mode ?? 'off') as line (line)}<li>{line}</li>{/each}
              </ul>
              {#if typeof document !== 'undefined' && document.fullscreenEnabled === false && !contest.my_exam?.exempt && !inSEBExam}
                <p class="muted small">This browser cannot enter full screen. Ask the person running the exam to exempt you after you start.</p>
              {/if}
            {:else if examText}<p class="exam-line">{examText}</p>{/if}
            <button type="button" class="btn btn-primary" disabled={phase === 'upcoming' || startBusy} aria-describedby="start-help" onclick={start}>
              {exam?.exam_mode ? 'Start the exam' : 'I agree, start the contest'}
            </button>
            <p id="start-help" class="muted small">
              {#if phase === 'upcoming'}
                You can start at <MonoDigits text={formatDateTime(contest.starts_at)} />.
              {:else}
                Pressing it records that you agreed, then opens the problems.
              {/if}
            </p>
            {#if startError}<p class="field-error" role="alert">{startError}</p>{/if}
          </div>
        </section>
      {/if}
      <p class="muted small">
        <button type="button" class="btn btn-link btn-compact help-link" onclick={() => (shell.help = true)}>Read the rules and how Run and Submit work</button>
      </p>
      <!-- Below the start button, so the button stays in the first screen on a phone. -->
      {#if contest.graded === true}
        <p class="muted small">Graded: results earn contest points. At least one Submit counts as taking part. Run does not. Points appear when the contest is over for everyone and results are shown.</p>
      {:else if contest.graded === false}
        <p class="muted small">Ungraded: practice, no points.</p>
      {/if}
      {#if organisedByText(contest.organised_by) !== ''}
        <p class="muted small">Organisers: {organisedByText(contest.organised_by)}</p>
      {/if}
      <ContactLine email={contest.contact_email} />
      <StreamNotice mode={streamMode} onresume={() => stream?.resume()} />
      {#if contest.description_md.trim() !== ''}
        <div class="description"><Markdown source={contest.description_md} /></div>
      {/if}
    </div>
  </div>
{:else}
  {@const endedAt = contest.my_window && contest.accepted ? contest.my_window.ends_at : contest.ends_at}
  {@const place = standings && !(standings.variant === 'frozen') ? placeFigure(standings) : null}
  <div class="page page-wide">
    <PageHeader
      title={contest.title}
      back={{ href: '/', label: 'Your contests' }}
      state={contest.state !== 'ended' ? { word: studentStateWord(contest.state), kind: studentState(contest.state) } : null}
    />
    <ContactLine email={contest.contact_email} />

    {#if timeUp}<p class="time-up" role="status">Time is up. Your submissions are saved.</p>{/if}
    {#if needsSEBRun}<p class="lead" role="status">Done. Your submissions are saved. You can close this page.</p>{/if}

    {#if label !== '' && !currentProblem}
      <p class="lead">This contest has no problem {label}.</p>
    {/if}

    <div class="page-split after">
      <div class="page-split-main">
        <!-- One lead, the place as the display figure, then one list of problems that open to their submissions. -->
        <section class="result" aria-labelledby="result-title">
          <h2 id="result-title">Your result</h2>
          {#if problems.length === 0}
            <p class="result-lead">Ended <MonoDigits text={formatDayTime(endedAt)} />. You did not take part in this contest.</p>
          {:else}
            {#if place}<PlaceFigure {place} />{/if}
            <p class="result-lead">
              Ended <MonoDigits text={formatDayTime(endedAt)} />. You scored <MonoDigits parts={scoreParts(totalScore, totalMax)} />.
            </p>
            {#if standings && standings.variant === 'frozen'}<p>{placeSentence(standings, true)}</p>{/if}
            {#if practice}<p class="muted">Practice is open: new submissions do not count.</p>{/if}
            <div class="action-row">
              <a class="btn btn-secondary" href="/contests/{encodeURIComponent(slug)}/standings">See the standings</a>
            </div>
            <ul class="problem-list" aria-label="Your problems">
              {#each problems as p (p.label)}
                {@const h = history[p.label]}
                <li>
                  <details class="subs" open={latestLabel === p.label} ontoggle={(e) => onToggle(e, p.label)}>
                    <summary>
                      <span class="mono letter">{p.label}</span>
                      <span class="ptitle">{p.title}{#if p.deleted} <Badge text="Deleted problem" />{/if}</span>
                      <span class="score"><MonoDigits parts={scoreParts(p.my_score ?? 0, p.max_score)} /></span>
                    </summary>
                    <div class="subs-body">
                      {#if !p.deleted}
                        <a class="btn btn-secondary btn-compact" href="/contests/{encodeURIComponent(slug)}/problems/{encodeURIComponent(p.label)}" aria-label="Open problem {p.label}">Open</a>
                      {/if}
                      {#if (p.my_submission_count ?? 0) === 0}
                        <p class="muted small">Not tried.</p>
                      {:else if h === 'loading' || h === undefined}
                        <p class="muted small" role="status">Loading submissions</p>
                      {:else if h === 'error'}
                        <p class="field-error">Your submissions could not load. Close and open this again.</p>
                      {:else}
                        <SubmissionList submissions={h} onjump={null} />
                      {/if}
                    </div>
                  </details>
                </li>
              {/each}
            </ul>
          {/if}
        </section>

        <!-- After the list, so the problems stay in the first screen on a phone. -->
        {#if contest.description_md.trim() !== ''}
          <section class="section" aria-labelledby="about-title">
            <h2 id="about-title">About this contest</h2>
            <div class="description"><Markdown source={contest.description_md} /></div>
          </section>
        {/if}

        {#if contest.editorial_md && contest.editorial_md.trim() !== ''}
          <section class="section" aria-labelledby="editorial-title">
            <h2 id="editorial-title">Editorial</h2>
            <Markdown source={contest.editorial_md} />
          </section>
        {/if}

        {#if (contest.announcements ?? []).length > 0 || (contest.my_clarifications ?? []).length > 0 || (contest.public_clarifications ?? []).length > 0}
          <details class="section messages-fold">
            <summary><h2 class="fold-title">Messages</h2></summary>
            <MessageList {contest} level={3} idPrefix="page-msg" />
          </details>
        {/if}
      </div>
    </div>
  </div>
{/if}

<style>
  .page {
    display: grid;
    gap: var(--space-2);
    max-width: var(--measure-form);
  }

  .lead {
    margin-top: var(--space-4);
    max-width: var(--measure-narrow);
  }

  .meta {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: 0 var(--space-2);
    color: var(--ink-muted);
  }

  /* The before-start page fills the width; its split holds the measure. */
  .page-wide {
    max-width: none;
  }

  .before {
    display: grid;
    gap: var(--space-4);
    min-width: 0;
    max-width: var(--measure-form);
    margin-top: var(--space-4);
  }

  /* Three facts in one row from 768 px, one per line on a phone. */
  .facts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-2) var(--space-5);
    margin: 0;
  }

  .facts div {
    display: grid;
    gap: 0;
  }

  .facts dt {
    color: var(--ink-muted);
    font-size: var(--fs-0);
  }

  .facts dd {
    margin: 0;
  }

  .honour-panel h2,
  .seb-done h2 {
    font-size: var(--fs-2);
  }

  .seb-done {
    display: grid;
    gap: var(--space-3);
    justify-items: start;
  }

  .help-link {
    height: auto;
    margin-inline-start: calc(-1 * var(--space-3));
    text-align: start;
    white-space: normal;
  }

  /* The countdown is the page's lead figure, digits in mono, words in Grotesk. */
  .countdown {
    display: grid;
    gap: var(--space-1);
  }

  .count-lead {
    color: var(--ink-muted);
    font-size: var(--fs-2);
  }

  .countdown .figure {
    font-size: var(--fs-5);
    line-height: var(--lh-tight);
  }

  .description {
    max-width: var(--measure-prose);
  }

  .preview-lead {
    margin-top: 0;
  }

  .preview-list {
    display: grid;
    gap: var(--space-1);
    padding: 0;
    list-style: none;
  }

  .preview-list a {
    display: inline-flex;
    align-items: center;
    min-height: var(--control-h-touch);
  }

  .section {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-5);
  }

  .section h2 {
    font-size: var(--fs-3);
  }

  .start {
    display: grid;
    justify-items: start;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }

  /* The exam options in one line, read before the button. */
  .exam-rules {
    margin: 0 0 var(--space-3);
    padding-left: var(--space-5);
  }
  .exam-line {
    max-width: var(--measure-prose);
    font-weight: 500;
  }

  .time-up {
    margin-top: var(--space-3);
    font-weight: 600;
  }

  .session-notice {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-2) var(--space-3);
    margin-bottom: var(--space-3);
    padding-block: var(--space-2);
    border-color: var(--part);
    background: var(--part-tint);
    font-size: var(--fs-0);
  }

  .after {
    margin-top: var(--space-5);
  }

  .result {
    display: grid;
    gap: var(--space-3);
  }

  .result-lead {
    font-size: var(--fs-2);
  }

  .problem-list {
    margin: var(--space-2) 0 0;
    padding: 0;
    list-style: none;
    border-top: var(--rule) solid var(--line);
  }

  .letter {
    margin-right: var(--space-3);
    color: var(--ink-muted);
    font-weight: 400;
  }

  .score {
    margin-inline-start: auto;
    white-space: nowrap;
  }

  .subs {
    border-bottom: var(--rule) solid var(--line);
  }

  .subs summary {
    display: flex;
    align-items: baseline;
    gap: var(--space-2);
    min-height: var(--control-h-touch);
    padding-block: var(--space-2);
    border-radius: var(--radius);
    font-weight: 500;
    line-height: var(--control-h);
    cursor: pointer;
  }

  .ptitle {
    min-width: 0;
  }

  .subs-body {
    display: grid;
    gap: var(--space-3);
    padding-bottom: var(--space-3);
  }

  .subs-body > .btn {
    justify-self: start;
  }

  .messages-fold summary {
    width: fit-content;
    border-radius: var(--radius);
    cursor: pointer;
  }

  .fold-title {
    display: inline;
  }
</style>
