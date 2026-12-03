<!--
  ExamCover: the exam-mode layer of a contest page (V225-10, V225-27),
  loaded only for an exam contest so it stays out of the student's first
  load. It watches full-screen exits and the dev tools keys (lib/exam.ts)
  and shows what the server says: "Exits left: k" while the student is in
  full screen; a cover after they leave it, saying the clock still runs,
  with one button that returns to full screen (focus lands on it); and,
  after the exit limit, an ended screen that says the code is saved. The
  covers fill the screen, so nothing behind them can be used.
  Props: `api` (the contest's API path), `exam` (the contest's rules),
  `fullscreen` (whether the page is in full screen), `onreturn`.
-->
<script lang="ts">
  import { untrack } from 'svelte';
  import { watchExam, type ExitAnswer } from '../lib/exam';
  import type { ExamOptions } from '../lib/contests';

  let { api, exam, fullscreen, onreturn }: { api: string; exam: ExamOptions; fullscreen: boolean; onreturn: () => void } = $props();

  let answer = $state.raw<ExitAnswer | null>(null);
  let button = $state<HTMLButtonElement | null>(null);

  const limit = $derived(answer?.allowed ?? exam.exam_exit_limit ?? 0);
  const left = $derived(exam.exam_on_limit === 'record' ? null : Math.max(0, limit - (answer?.exits ?? 0)));

  $effect(() => {
    if (answer?.ended) return;
    return untrack(() =>
      watchExam(api, (a) => {
        if (!answer || a.exits >= answer.exits) answer = a;
      }),
    );
  });

  $effect(() => {
    if (!fullscreen && !answer?.ended) button?.focus();
  });
</script>

{#if answer?.ended}
  <div class="cover" role="alertdialog" aria-modal="true" aria-labelledby="exam-ended-title" aria-describedby="exam-ended-text">
    <h1 id="exam-ended-title">Exam ended</h1>
    <p id="exam-ended-text" class="lead">
      Your exam ended because you left full screen more than {limit} {limit === 1 ? 'time' : 'times'}. Your code is saved. Ask the person running the exam if this was a mistake.
    </p>
    <a class="btn btn-secondary" href="/">Your contests</a>
  </div>
{:else if !fullscreen}
  <div class="cover" role="alertdialog" aria-modal="true" aria-label="You left full screen" aria-describedby="exam-cover-text">
    <p id="exam-cover-text" class="lead">You left full screen. The clock is still running.{left === null ? '' : ` Exits left: ${left}.`}</p>
    <button bind:this={button} type="button" class="btn btn-primary" onclick={onreturn}>Return to full screen</button>
  </div>
{:else if left !== null}
  <p class="banner session-notice" role="status">Exits left: {left}</p>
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
