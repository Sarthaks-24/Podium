<!--
  ExamCover: the exam-mode layer of a contest page (V225-10, V225-27, V226-8),
  loaded only for an exam contest so it stays out of the student's first
  load. It watches exam exits (leaving full screen, hiding the page, or losing
  window focus past the grace period) and the dev tools keys (lib/exam.ts)
  and shows what the server says: "Exits left: k" while the student is in
  full screen; a cover after they leave it, saying the clock still runs,
  with one button that returns to full screen or the exam (focus lands on it);
  and, after the exit limit, an ended screen that says the code is saved. The
  covers fill the screen, so nothing behind them can be used.
  It also keeps the page to one window (V225-18): it claims this tab's window
  id, and when another window is the current one it shows a cover with one
  button, "Use this window instead", that takes over.
  When staff let the student back in, `letBack` changes and the ended screen
  gives way to the contest with one exit left.
  Inside Safe Exam Browser (`inSEB` true), SEB runs as a kiosk without browser
  full screen, so full-screen covers, side-panel covers and exit counting are
  skipped while dev tools signs, single-window claims and the ended dialog with
  plain exit remain active (DR-1).
  Props: `api` (the contest's API path), `slug`, `exam` (the contest's rules),
  `initial` (the student's exam state from GET /api/contests/{slug}, if any),
  `fullscreen` (whether the page is in full screen), `onreturn`, `onleft`
  (reports exits left for the workspace banner slot), `letBack`, `inSEB`.
-->
<script lang="ts">
  import { untrack } from 'svelte';
  import SEBExitPanel from './SEBExitPanel.svelte';
  import { claimWindow, closeWindow, openWindow, watchExam, type ExitAnswer } from '../lib/exam';
  import type { ExamOptions, PanelMode, StudentExam } from '../lib/contests';

  let {
    api,
    slug,
    exam,
    initial = null,
    initialAt = 0,
    fullscreen,
    panelMode = 'off',
    onreturn,
    onleft,
    onhide,
    letBack = 0,
    inSEB = false,
  }: {
    api: string;
    slug: string;
    exam: ExamOptions;
    initial?: StudentExam | null;
    initialAt?: number;
    fullscreen: boolean;
    panelMode?: PanelMode;
    onreturn: () => void;
    onleft?: (left: number | null) => void;
    onhide?: (hidden: boolean) => void;
    letBack?: number;
    inSEB?: boolean;
  } = $props();

  let answer = $state.raw<ExitAnswer | null>(null);
  let coverDialog = $state<HTMLDialogElement | null>(null);
  let button = $state<HTMLButtonElement | null>(null);
  let other = $state(false);
  let takeButton = $state<HTMLButtonElement | null>(null);
  let switchedAway = $state(false);
  let switchButton = $state<HTMLButtonElement | null>(null);
  let rawNarrowed = $state(false);
  let narrowed = $state(false);
  let shapeChecked = $state(false);
  let wasEnded = false;
  let localEndedAt = 0;

  const exempt = $derived(initial?.exempt === true || inSEB);
  const effectivePanelMode = $derived<PanelMode>(exempt ? 'off' : panelMode);
  const ended = $derived(answer?.ended ?? initial?.ended ?? false);
  const coverKind = $derived<'ended' | 'other' | 'fullscreen' | 'panel' | 'switched' | null>(
    ended
      ? 'ended'
      : other
        ? 'other'
        : !exempt && !fullscreen
          ? 'fullscreen'
          : !exempt && panelMode === 'cover' && narrowed
            ? 'panel'
            : !exempt && switchedAway
              ? 'switched'
              : null,
  );
  const hideStatement = $derived(coverKind !== null || (effectivePanelMode === 'cover' && (!shapeChecked || rawNarrowed)));

  // Keep local state in sync with server truth on load, reload, reset exits, or let back.
  // Never clear switchedAway on routine background refetches unless transitioning out of ended.
  // Ignore only a pre-exit snapshot whose request started before a local exit ended the attempt.
  $effect(() => {
    if (initial) {
      if (localEndedAt > 0 && !initial.ended && initialAt < localEndedAt) return;
      answer = { exits: initial.exits, allowed: initial.allowed, ended: initial.ended };
      if ((wasEnded || localEndedAt > 0) && !initial.ended) {
        switchedAway = false;
        localEndedAt = 0;
      } else if (initial.ended) {
        localEndedAt = 0;
      }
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

  // Staff let this student back in: optimistic reset until the contest refetch lands with the chosen allowance.
  $effect(() => {
    if (letBack > 0) {
      answer = { exits: 0, allowed: 1, ended: false };
      switchedAway = false;
      wasEnded = false;
      localEndedAt = 0;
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
    onhide?.(hideStatement);
    return () => onhide?.(false);
  });

  // Dropping panel_mode to off (or exempting the student) clears narrowing immediately without waiting for the 1 s poll.
  $effect(() => {
    if (effectivePanelMode === 'off') {
      rawNarrowed = false;
      narrowed = false;
    }
    window.dispatchEvent(new Event('resize'));
  });

  $effect(() => {
    if (ended) return;
    return untrack(() =>
      watchExam(
        api,
        (a) => {
          answer = a;
          if (a.ended) localEndedAt = Date.now();
        },
        () => {
          if (!exempt) switchedAway = true;
        },
        {
          getPanelMode: () => effectivePanelMode,
          getCountExits: () => !exempt,
          onRawNarrowed: (on) => {
            shapeChecked = true;
            rawNarrowed = on;
          },
          onNarrowed: (on) => {
            narrowed = on;
          },
        },
      ),
    );
  });

  // Open the cover in the browser Top Layer via showModal() so it sits above
  // any open modal dialog and natively traps Tab focus away from the workspace.
  $effect(() => {
    const el = coverDialog;
    if (!el || !coverKind) return;
    if (!el.open) {
      try {
        el.showModal();
      } catch {
        // Fallback for non-modal test environments.
      }
    }
    if (coverKind === 'other') takeButton?.focus();
    else if (coverKind === 'fullscreen') button?.focus();
    else if (coverKind === 'panel') el.focus();
    else if (coverKind === 'switched') switchButton?.focus();
    return () => {
      if (el.open) el.close();
    };
  });

  function blockEscape(e: KeyboardEvent) {
    if (e.key === 'Escape') e.preventDefault();
  }
</script>

{#if coverKind === 'ended'}
  <dialog
    bind:this={coverDialog}
    class="cover"
    data-undismissable
    role="alertdialog"
    aria-modal="true"
    aria-labelledby="exam-ended-title"
    aria-describedby="exam-ended-text"
    oncancel={(e) => e.preventDefault()}
    onkeydown={blockEscape}
  >
    <h1 id="exam-ended-title">{initial?.finished ? 'Exam finished' : 'Exam ended'}</h1>
    <p id="exam-ended-text" class="lead">
      {#if initial?.finished}
        You finished the exam. Your submissions are saved.
      {:else}
        Your exam ended because you left full screen more than {limit} {limit === 1 ? 'time' : 'times'}. Your code is saved. Ask the person running the exam if this was a mistake.
      {/if}
    </p>
    {#if inSEB}<SEBExitPanel {slug} />{:else}<a class="btn btn-secondary" href="/">Your contests</a>{/if}
  </dialog>
{:else if coverKind === 'other'}
  <dialog
    bind:this={coverDialog}
    class="cover"
    data-undismissable
    role="alertdialog"
    aria-modal="true"
    aria-label="Exam open in another window"
    aria-describedby="exam-other-text"
    oncancel={(e) => e.preventDefault()}
    onkeydown={blockEscape}
  >
    <p id="exam-other-text" class="lead">This exam is now open in another window.</p>
    <button bind:this={takeButton} type="button" class="btn btn-primary" onclick={takeOver}>Use this window instead</button>
  </dialog>
{:else if coverKind === 'fullscreen'}
  <dialog
    bind:this={coverDialog}
    class="cover"
    data-undismissable
    role="alertdialog"
    aria-modal="true"
    aria-label="You left full screen"
    aria-describedby="exam-cover-text"
    oncancel={(e) => e.preventDefault()}
    onkeydown={blockEscape}
  >
    <p id="exam-cover-text" class="lead">You left full screen. The clock is still running.{left === null ? '' : ` Exits left: ${left}.`}</p>
    <button bind:this={button} type="button" class="btn btn-primary" onclick={returnToFullscreen}>Return to full screen</button>
  </dialog>
{:else if coverKind === 'panel'}
  <dialog
    bind:this={coverDialog}
    class="cover"
    tabindex="-1"
    data-undismissable
    role="alertdialog"
    aria-modal="true"
    aria-label="Close the side panel"
    aria-describedby="exam-panel-text"
    oncancel={(e) => e.preventDefault()}
    onkeydown={blockEscape}
  >
    <p id="exam-panel-text" class="lead">
      Close the side panel beside this page to continue. The clock is still running. If no panel is open, tell the person running the exam. This may be recorded for staff review.
    </p>
  </dialog>
{:else if coverKind === 'switched'}
  <dialog
    bind:this={coverDialog}
    class="cover"
    data-undismissable
    role="alertdialog"
    aria-modal="true"
    aria-label="You left the exam window"
    aria-describedby="exam-switch-text"
    oncancel={(e) => e.preventDefault()}
    onkeydown={blockEscape}
  >
    <p id="exam-switch-text" class="lead">You left the exam window. The clock is still running.{left === null ? '' : ` Exits left: ${left}.`}</p>
    <button bind:this={switchButton} type="button" class="btn btn-primary" onclick={() => (switchedAway = false)}>Return to the exam</button>
  </dialog>
{/if}

<style>
  .cover {
    position: fixed;
    inset: 0;
    width: 100vw;
    max-width: none;
    height: 100dvh;
    max-height: none;
    margin: 0;
    border: 0;
    z-index: var(--z-toast);
    padding: var(--space-5);
    background: var(--paper);
    color: var(--ink);
    text-align: center;
  }
  .cover[open] {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: var(--space-5);
  }
  .cover::backdrop {
    background: var(--paper);
  }
</style>
