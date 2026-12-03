<!--
  ExamCover: the exam-mode layer of a contest page (V225-10, V225-27),
  loaded only for an exam contest so it stays out of the student's first
  load. It watches full-screen exits and the dev tools keys (lib/exam.ts)
  and shows what the server says: "Exits left: k" while the student is in
  full screen; a cover after they leave it, saying the clock still runs,
  with one button that returns to full screen (focus lands on it); and,
  after the exit limit, an ended screen that says the code is saved. The
  covers fill the screen, so nothing behind them can be used.
  It also keeps the page to one window (V225-18): it claims this tab's window
  id, and when another window is the current one it shows a cover with one
  button, "Use this window instead", that takes over.
  When staff let the student back in, `letBack` changes and the ended screen
  gives way to the contest with one exit left.
  Props: `api` (the contest's API path), `slug`, `exam` (the contest's rules),
  `initial` (the student's exam state from GET /api/contests/{slug}, if any),
  `fullscreen` (whether the page is in full screen), `onreturn`, `onleft`
  (reports exits left for the workspace banner slot), `letBack`.
-->
<script lang="ts">
  import { untrack } from 'svelte';
  import { claimWindow, closeWindow, openWindow, watchExam, type ExitAnswer } from '../lib/exam';
  import type { ExamOptions } from '../lib/contests';

  type InitialExam = { exits: number; allowed: number; ended: boolean; exempt: boolean };

  let {
    api,
    slug,
    exam,
    initial = null,
    fullscreen,
    onreturn,
    onleft,
    letBack = 0,
  }: {
    api: string;
    slug: string;
    exam: ExamOptions;
    initial?: InitialExam | null;
    fullscreen: boolean;
    onreturn: () => void;
    onleft?: (left: number | null) => void;
    letBack?: number;
  } = $props();

  let answer = $state.raw<ExitAnswer | null>(null);
  let button = $state<HTMLButtonElement | null>(null);
  let other = $state(false);
  let takeButton = $state<HTMLButtonElement | null>(null);
  let switchedAway = $state(false);
  let switchButton = $state<HTMLButtonElement | null>(null);
  let wasEnded = false;

  const exempt = $derived(initial?.exempt === true);
  const ended = $derived(answer?.ended ?? initial?.ended ?? false);

  // Keep local state in sync with server truth on load, reload, reset exits, or let back.
  // Never clear switchedAway on routine background refetches unless transitioning out of ended.
  $effect(() => {
    if (initial) {
      answer = { exits: initial.exits, allowed: initial.allowed, ended: initial.ended };
      if (wasEnded && !initial.ended) switchedAway = false;
      wasEnded = initial.ended;
    }
  });

  // Claim this tab's window while the attempt is active; check again when the tab
  // is shown, so a window another tab took over learns it before the student types on.
  $effect(() => {
    if (ended) return;
    const recheck = () => {
      if (!document.hidden && !other && !ended) void claimWindow(api, false).then((ok) => (other = !ok), () => undefined);
    };
    void openWindow(api, slug).then((ok) => (other = !ok), () => undefined);
    document.addEventListener('visibilitychange', recheck);
    window.addEventListener('focus', recheck);
    return () => {
      document.removeEventListener('visibilitychange', recheck);
      window.removeEventListener('focus', recheck);
      closeWindow();
    };
  });

  // Staff let this student back in: the server allows one more exit.
  $effect(() => {
    if (letBack > 0) {
      answer = { exits: 0, allowed: 1, ended: false };
      switchedAway = false;
      wasEnded = false;
    }
  });

  function returnToFullscreen() {
    switchedAway = false;
    onreturn();
  }

  async function takeOver() {
    other = !(await claimWindow(api, true).catch(() => false));
  }

  const limit = $derived(answer?.allowed ?? initial?.allowed ?? exam.exam_exit_limit ?? 0);
  const left = $derived(exam.exam_on_limit === 'record' ? null : Math.max(0, limit - (answer?.exits ?? initial?.exits ?? 0)));

  $effect(() => {
    onleft?.(exempt || ended ? null : left);
    return () => onleft?.(null);
  });

  $effect(() => {
    if (ended) return;
    return untrack(() =>
      watchExam(
        api,
        (a) => {
          answer = a;
        },
        () => {
          if (!exempt) switchedAway = true;
        },
      ),
    );
  });

  $effect(() => {
    if (other && !ended) takeButton?.focus();
    else if (!exempt && !fullscreen && !ended) button?.focus();
    else if (!exempt && switchedAway && !ended) switchButton?.focus();
  });
</script>

{#if ended}
  <div class="cover" role="alertdialog" aria-modal="true" aria-labelledby="exam-ended-title" aria-describedby="exam-ended-text">
    <h1 id="exam-ended-title">Exam ended</h1>
    <p id="exam-ended-text" class="lead">
      Your exam ended because you left full screen more than {limit} {limit === 1 ? 'time' : 'times'}. Your code is saved. Ask the person running the exam if this was a mistake.
    </p>
    <a class="btn btn-secondary" href="/">Your contests</a>
  </div>
{:else if other}
  <div class="cover" role="alertdialog" aria-modal="true" aria-label="Exam open in another window" aria-describedby="exam-other-text">
    <p id="exam-other-text" class="lead">This exam is now open in another window.</p>
    <button bind:this={takeButton} type="button" class="btn btn-primary" onclick={takeOver}>Use this window instead</button>
  </div>
{:else if !exempt && !fullscreen}
  <div class="cover" role="alertdialog" aria-modal="true" aria-label="You left full screen" aria-describedby="exam-cover-text">
    <p id="exam-cover-text" class="lead">You left full screen. The clock is still running.{left === null ? '' : ` Exits left: ${left}.`}</p>
    <button bind:this={button} type="button" class="btn btn-primary" onclick={returnToFullscreen}>Return to full screen</button>
  </div>
{:else if !exempt && switchedAway}
  <div class="cover" role="alertdialog" aria-modal="true" aria-label="You left the exam window" aria-describedby="exam-switch-text">
    <p id="exam-switch-text" class="lead">You left the exam window. The clock is still running.{left === null ? '' : ` Exits left: ${left}.`}</p>
    <button bind:this={switchButton} type="button" class="btn btn-primary" onclick={() => (switchedAway = false)}>Return to the exam</button>
  </div>
{/if}

<style>
  .cover {
    position: fixed;
    inset: 0;
    z-index: var(--z-toast);
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--space-5);
    padding: var(--space-5);
    background: var(--paper);
    color: var(--ink);
    text-align: center;
  }
</style>
