<!--
  SEBSheet: the printable organiser sheet for a Safe Exam Browser contest
  (v3.0.0 stage E), at /admin/contests/:id/seb-sheet. Organisers and admins
  only. Opening it asks POST /api/admin/contests/:id/seb/sheet, which writes
  an audit row, so the master code is never shown without a record. The code
  is shown as soon as the sheet opens on purpose: the page is a printable
  organiser sheet, marked secret, and the open is the audited act. The sheet
  is a secret: it holds the master code and is kept at the room desk. It lists
  the outage step first, then the crash steps (V300-40, V300-83). No step
  needs a terminal. The quit path never appears on it. The page prints on one
  or two sheets; print styles hide the app chrome. Props: id, the contest id.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import MonoDigits from '../components/MonoDigits.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PageState from '../components/PageState.svelte';
  import { errorText, sendJSON } from '../lib/api';
  import { formatDayTime } from '../lib/format';
  import { setTitle } from '../lib/head';
  import { routeTitle } from '../lib/routing';

  let { id }: { id: string } = $props();

  interface Sheet {
    title: string;
    slug: string;
    master_code: string;
    starts_at: number;
    ends_at: number;
    reconnect_limit: number;
  }

  let sheet = $state<Sheet | null>(null);
  let error = $state('');
  let destroyed = false;

  async function load() {
    error = '';
    try {
      const next = await sendJSON<Sheet>('POST', `/api/admin/contests/${encodeURIComponent(id)}/seb/sheet`);
      if (destroyed) return;
      sheet = next;
      setTitle(routeTitle('contest-seb-sheet'), next.title);
    } catch (e) {
      if (destroyed) return;
      error = errorText(e);
    }
  }

  onMount(() => {
    setTitle(routeTitle('contest-seb-sheet'));
    void load();
    return () => {
      destroyed = true;
    };
  });
</script>

<div class="chrome">
  <PageHeader
    title="Organiser sheet"
    crumbs={[{ label: 'Contests', href: '/admin/contests' }, { label: 'Exam', href: `/admin/contests/${id}/exam` }, { label: 'Organiser sheet' }]}
  />
</div>

{#if error}
  <PageState kind="error" message={error} onretry={() => void load()} />
{:else if !sheet}
  <PageState kind="loading" message="Opening the sheet" />
{:else}
  <article class="sheet">
    <p class="secret-note"><strong>Secret.</strong> Keep this sheet at the room desk. Do not photograph it, post it or leave it where students can see it.</p>
    <h2 class="title">{sheet.title}</h2>
    <p class="muted">Starts <MonoDigits text={formatDayTime(sheet.starts_at)} />, ends <MonoDigits text={formatDayTime(sheet.ends_at)} />. Each student has <MonoDigits text={String(sheet.reconnect_limit)} /> reconnects.</p>

    <h3>Master code</h3>
    <p class="code mono" aria-label="Master code">{sheet.master_code}</p>
    <p class="muted">One code per contest. Two rooms in one contest share it. Anyone who learns it can quit Safe Exam Browser or unlock a relaunch. It shows as dots when typed. Podium detects relaunches by flag and does not prevent them.</p>

    <h3>Server or Wi-Fi is down</h3>
    <ol>
      <li>Read out the master code to the room.</li>
      <li>Each student waits for Safe Exam Browser's error page, then types the code into Safe Exam Browser's own quit box. On a Mac over Wi-Fi the error page can take a while.</li>
      <li>After a read-out the code is known to the room. Treat it as spent and rely on the flags list afterwards.</li>
      <li>When the server is back, students open the contest page in their normal browser, make a new run password and open Safe Exam Browser again. Relaunches after an outage cost no reconnect.</li>
      <li>Give lost time back with a personal extension on the Live page.</li>
    </ol>

    <h3>One student's Safe Exam Browser crashed or was closed</h3>
    <ol>
      <li>Safe Exam Browser shows a red screen about reopening a locked exam. It needs the master code.</li>
      <li>Type the master code yourself, with the student looking away. Never say it aloud.</li>
      <li>The student makes a new run password in their normal browser and signs in again. This uses one reconnect. Their saved answers stay.</li>
      <li>Give lost time back with a personal extension on the Live page.</li>
      <li>If they have no reconnects left, use Give one more reconnect on the Exam page.</li>
    </ol>

    <h3>Student cannot sign in or cannot leave after the exam</h3>
    <ol>
      <li>Open the Exam page and find the student in Needs attention or the Students list.</li>
      <li>Show the run password if they forgot it. Each show is logged.</li>
      <li>If Leave Safe Exam Browser does not close Safe Exam Browser after the exam, type the master code in Safe Exam Browser's own quit box.</li>
      <li>If a student still cannot get in, switch that student to browser mode and give a reason. If most of the room is stuck, use Turn off SEB for everyone.</li>
    </ol>

    <p class="muted foot">No step on this sheet needs a terminal.</p>
    <button type="button" class="btn chrome" onclick={() => window.print()}>Print the sheet</button>
  </article>
{/if}

<style>
  .sheet {
    max-width: var(--measure-form);
    margin-top: var(--space-4);
  }

  .secret-note {
    padding: var(--space-3);
    border: calc(2 * var(--rule)) solid currentColor;
  }

  .title {
    margin-top: var(--space-4);
  }

  h3 {
    margin-top: var(--space-5);
    font-size: var(--fs-sub);
  }

  ol {
    padding-left: var(--space-5);
    display: grid;
    gap: var(--space-2);
  }

  .code {
    font-size: var(--fs-4);
    letter-spacing: 0.04em;
    word-break: break-all;
  }

  .mono {
    font-family: var(--font-mono);
  }

  .foot {
    margin-top: var(--space-5);
  }

  button.chrome {
    margin-top: var(--space-4);
  }

  @media print {
    .chrome,
    :global(header),
    :global(nav),
    :global(footer) {
      display: none !important;
    }
  }
</style>
