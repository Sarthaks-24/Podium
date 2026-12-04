<!--
  PeopleTab: the People tab of the Dashboard, the list of people who may
  sign in (V4-15). Every person is one row: students, organisers, admins
  and owners. The counts line says how many are on the list, how many
  signed in and how many never came. A filter narrows a long list. Each row
  shows the role (a select when the viewer may change it, with only the
  roles they may give: an admin sees student and organiser, V4-16) and
  Remove, which deletes someone who never signed in and disables and signs
  out someone who did; both ask first. "Add people" takes one address or a
  pasted list: Check runs a dry run and shows the three counts, then "Add
  N people" saves. Refused sign-ins list the Google addresses that tried
  and were not on the list, each with Let in. Both lists show 50 rows a
  page with Previous and Next (V211-21), and a Role select beside the
  search narrows the list by role (V211-65). For an admin or the owner,
  Submissions on a row opens that person's history, newest first, with the
  code of each (GET /api/admin/people/{id}/submissions; opening code is
  audited by the server). When `exportAllowed` is true, "Export data" opens
  the personal data export dialog (POST /api/admin/people/{id}/export). The
  rules are the server's (server/internal/auth/rules.go); this only hides
  what it would refuse. Props: `list`, `counts`, `refused` (from GET
  /api/admin/people), `viewer` (the person signed in), `origin` (the site's
  address), `exportAllowed` (whether Export data is offered), `onreload`
  (fetch the list again after a change) and `onforbidden` (the person lost
  the Dashboard).
-->
<script lang="ts">
  import { tick } from 'svelte';
  import ConfirmDialog from '../ConfirmDialog.svelte';
  import CodeView from '../CodeView.svelte';
  import Dialog from '../Dialog.svelte';
  import MonoDigits from '../MonoDigits.svelte';
  import { polite } from '../../lib/announce.svelte';
  import { NETWORK_MESSAGE, UNEXPECTED_MESSAGE, errorText, getJSON, sendJSON } from '../../lib/api';
  import { countOf, formatDateTime, roleLabel } from '../../lib/format';
  import { pageOf } from '../../lib/paging';
  import {
    mayChange,
    personLabel,
    roleWord,
    rolesFor,
    settingsRefused,
    type ImportResult,
    type ListCounts,
    type ListedPerson,
    type Refusal,
    type Viewer,
  } from '../../lib/people';
  import { runMode } from '../../lib/mode.svelte';
  import { RequestSequence } from '../../lib/requestSequence';
  import type { Role } from '../../lib/session.svelte';
  import { showToast } from '../../lib/toast.svelte';

  interface Props {
    list: ListedPerson[];
    counts: ListCounts;
    refused: Refusal[];
    viewer: Viewer;
    origin: string;
    exportAllowed?: boolean;
    onreload: () => Promise<void>;
    onforbidden: () => void;
  }

  let { list, counts, refused, viewer, origin, exportAllowed = false, onreload, onforbidden }: Props = $props();

  type Pending = { kind: 'remove'; person: ListedPerson } | { kind: 'role'; person: ListedPerson; role: Role } | null;

  const PAGE_SIZE = 50;
  const ROLE_CHOICES: { value: 'all' | Role; label: string }[] = [
    { value: 'all', label: 'All roles' },
    { value: 'student', label: 'Students' },
    { value: 'organiser', label: 'Organisers' },
    { value: 'admin', label: 'Admins' },
    { value: 'owner', label: 'Owners' },
  ];

  let filter = $state('');
  let roleFilter = $state<'all' | Role>('all');
  // Separate page state for the two lists; the page shown is clamped by pageOf.
  let peoplePage = $state(1);
  let refusedPage = $state(1);
  let paste = $state('');
  let preview = $state<ImportResult | null>(null);
  let checking = $state(false);
  let adding = $state(false);
  let addError = $state('');
  let pending = $state<Pending>(null);
  let busy = $state(false);
  const EXPORT_SECTIONS = [
    { id: 'profile', label: 'Profile and sign-in sessions' },
    { id: 'contests', label: 'Contests, extensions and points' },
    { id: 'bans', label: 'Bans' },
    { id: 'drafts', label: 'Saved drafts' },
    { id: 'questions', label: 'Contest questions' },
    { id: 'submissions', label: 'Submissions and sample test results' },
    { id: 'battles', label: 'Battles' },
    { id: 'integrity', label: 'Integrity events and decisions' },
  ] as const;
  let exportPerson = $state<ListedPerson | null>(null);
  let exportSections = $state<Record<string, boolean>>({});
  let exportFormat = $state<'json' | 'zip'>('json');
  let exportReason = $state('');
  let exportError = $state('');
  let exportBusy = $state(false);

  function openExport(person: ListedPerson) {
    exportPerson = person;
    exportSections = Object.fromEntries(EXPORT_SECTIONS.map((s) => [s.id, true]));
    exportFormat = 'json';
    exportReason = '';
    exportError = '';
  }

  function closeExport() {
    if (exportBusy) return;
    exportPerson = null;
    exportError = '';
  }

  function attachmentName(header: string | null, fallback: string): string {
    const match = header?.match(/filename="([^"]+)"/);
    return match?.[1] || fallback;
  }

  async function submitExport(event: SubmitEvent) {
    event.preventDefault();
    const person = exportPerson;
    if (!person || exportBusy) return;
    const sections = EXPORT_SECTIONS.filter((s) => exportSections[s.id]).map((s) => s.id);
    if (sections.length === 0) {
      exportError = 'Choose at least one section to export.';
      return;
    }
    const reason = exportReason.trim();
    if (reason.length < 10 || reason.length > 500) {
      exportError = 'Give a reason between 10 and 500 characters.';
      return;
    }
    exportBusy = true;
    exportError = '';
    try {
      let res: Response;
      try {
        res = await fetch(`/api/admin/people/${person.id}/export`, {
          method: 'POST',
          credentials: 'same-origin',
          cache: 'no-store',
          headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
          body: JSON.stringify({ sections, format: exportFormat, reason }),
        });
      } catch {
        exportError = NETWORK_MESSAGE;
        return;
      }
      if (!res.ok) {
        let code = '';
        let message = UNEXPECTED_MESSAGE;
        let fieldDetail = '';
        try {
          const parsed = (await res.json()) as { error?: { code?: string; message?: string; fields?: Record<string, string> } };
          if (parsed.error?.code) code = parsed.error.code;
          if (parsed.error?.message) message = parsed.error.message;
          if (parsed.error?.fields) {
            fieldDetail = Object.values(parsed.error.fields).filter(Boolean).join(' ');
          }
        } catch {
          // Leave default unexpected error sentence.
        }
        if (res.status === 401) {
          exportPerson = null;
          window.location.assign('/signin');
          return;
        }
        if (res.status === 403 && code === 'forbidden') {
          exportPerson = null;
          onforbidden();
          return;
        }
        exportError = fieldDetail || message;
        return;
      }
      let blob: Blob;
      try {
        blob = await res.blob();
      } catch {
        exportError = NETWORK_MESSAGE;
        return;
      }
      const filename = attachmentName(res.headers.get('Content-Disposition'), `podium-data-${person.id}.${exportFormat}`);
      const url = URL.createObjectURL(blob);
      const link = document.createElement('a');
      link.href = url;
      link.download = filename;
      document.body.appendChild(link);
      link.click();
      link.remove();
      URL.revokeObjectURL(url);
      exportPerson = null;
      showToast(`Exported data for ${personLabel(person)}`);
    } finally {
      exportBusy = false;
    }
  }
  type PersonSubmission = { id:number; contest_id?:number; contest_title?:string; problem_label?:string; problem_id:number; created_at:number; state:string; verdict:string; score:number; max_score:number };
  let selectedPerson = $state<ListedPerson | null>(null);
  let personSubmissions = $state<PersonSubmission[]>([]);
  let personSubmissionPage = $state(1);
  let morePersonSubmissions = $state(false);
  let submissionsError = $state('');
  let codeSource = $state('');
  let codeFor = $state<PersonSubmission | null>(null);
  let loadingSubmissions = $state(false);
  let historyHeading = $state<HTMLHeadingElement | null>(null);
  let codeHeading = $state<HTMLHeadingElement | null>(null);
  let historyOpener: HTMLElement | null = null;
  // Only the newest answer is applied, so a slow reply for one person never
  // lands under another person's heading.
  const historyRequests = new RequestSequence();
  const codeRequests = new RequestSequence();

  async function openSubmissions(person: ListedPerson, page = 1) {
    const request = historyRequests.next();
    codeRequests.next();
    if (page === 1) {
      if (selectedPerson?.id !== person.id) historyOpener = document.activeElement as HTMLElement | null;
      selectedPerson = person;
      personSubmissions = [];
      morePersonSubmissions = false;
      codeSource = '';
      codeFor = null;
    }
    submissionsError = '';
    loadingSubmissions = true;
    try {
      const data = await getJSON<{ submissions: PersonSubmission[]; page: number; has_more: boolean }>(`/api/admin/people/${person.id}/submissions?page=${page}`);
      if (!historyRequests.isCurrent(request)) return;
      // A new submission between pages shifts the next page by one row, so
      // rows already shown are dropped rather than listed twice.
      const shownIds = new Set(personSubmissions.map((s) => s.id));
      personSubmissions = page === 1 ? data.submissions : [...personSubmissions, ...data.submissions.filter((s) => !shownIds.has(s.id))];
      personSubmissionPage = data.page;
      morePersonSubmissions = data.has_more;
    } catch (err) {
      if (historyRequests.isCurrent(request)) submissionsError = errorText(err);
    } finally {
      if (historyRequests.isCurrent(request)) loadingSubmissions = false;
    }
    if (page === 1 && historyRequests.isCurrent(request)) historyHeading?.focus();
  }

  function closeSubmissions() {
    historyRequests.next();
    codeRequests.next();
    selectedPerson = null;
    codeSource = '';
    codeFor = null;
    submissionsError = '';
    loadingSubmissions = false;
    historyOpener?.focus();
    historyOpener = null;
  }

  async function openCode(item: PersonSubmission) {
    const request = codeRequests.next();
    submissionsError = '';
    try {
      const sub = await getJSON<{ source?: string }>(`/api/submissions/${item.id}`);
      if (!codeRequests.isCurrent(request)) return;
      codeSource = sub.source ?? '';
      codeFor = item;
      await tick();
      codeHeading?.focus();
    } catch (err) {
      if (codeRequests.isCurrent(request)) submissionsError = errorText(err);
    }
  }

  function submissionWhere(item: PersonSubmission): string {
    return `${item.contest_title || 'Outside a contest'}${item.problem_label ? `, problem ${item.problem_label}` : ''}`;
  }

  const shown = $derived.by(() => {
    const q = filter.trim().toLowerCase();
    return list.filter((p) => (roleFilter === 'all' || p.role === roleFilter) && (q === '' || p.email.toLowerCase().includes(q) || p.name.toLowerCase().includes(q)));
  });
  const view = $derived(pageOf(shown, peoplePage, PAGE_SIZE));
  const refusedView = $derived(pageOf(refused, refusedPage, PAGE_SIZE));

  // Moves to another page. When the button just used is now disabled, focus
  // goes to the other one, or to the heading when both are.
  async function turn(key: string, headingId: string, step: -1 | 1) {
    const now = key === 'people' ? view.page : refusedView.page;
    const pages = key === 'people' ? view.pages : refusedView.pages;
    const to = Math.min(Math.max(1, now + step), pages);
    if (key === 'people') peoplePage = to;
    else refusedPage = to;
    await tick();
    const prev = document.getElementById(`${key}-prev`) as HTMLButtonElement | null;
    const next = document.getElementById(`${key}-next`) as HTMLButtonElement | null;
    const used = step < 0 ? prev : next;
    if (used && !used.disabled) return;
    const other = step < 0 ? next : prev;
    if (other && !other.disabled) other.focus();
    else document.getElementById(headingId)?.focus();
  }
  const roles = $derived(rolesFor(viewer));

  const confirmCopy = $derived.by(() => {
    if (pending?.kind === 'remove') {
      const came = pending.person.last_login_at !== null;
      return {
        title: `Remove ${personLabel(pending.person)} from the list?`,
        body: came
          ? 'They are signed out on every device and cannot sign in again. Their submissions and results stay.'
          : 'They have not signed in yet, so their entry is deleted.',
        label: came ? 'Remove and sign out' : 'Remove',
      };
    }
    if (pending?.kind === 'role') {
      const to = pending.role;
      return {
        title: to === 'student' ? `Make ${personLabel(pending.person)} a student?` : `Make ${personLabel(pending.person)} an ${roleWord(to)}?`,
        body:
          to === 'student'
            ? 'They are signed out everywhere and keep only a student\'s view when they sign in again.'
            : to === 'organiser'
              ? 'They can write problems and run contests.'
              : to === 'admin'
                ? 'They can also manage students and organisers on this Dashboard.'
                : 'They can do everything, including the organisation details and other admins.',
        label: 'Change role',
      };
    }
    return { title: '', body: '', label: 'Remove' };
  });

  function askRole(event: Event, person: ListedPerson) {
    const select = event.currentTarget as HTMLSelectElement;
    const next = select.value as Role;
    // The select keeps showing the current role until the change is confirmed.
    select.value = person.role;
    if (next !== person.role) pending = { kind: 'role', person, role: next };
  }

  async function check(event: SubmitEvent) {
    event.preventDefault();
    addError = '';
    preview = null;
    if (paste.trim() === '') {
      addError = 'Enter an email address, or paste a list of them.';
      document.getElementById('people-paste')?.focus();
      return;
    }
    checking = true;
    try {
      preview = await sendJSON<ImportResult>('POST', '/api/admin/people/import', { text: paste, dry_run: true });
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) addError = errorText(err);
    } finally {
      checking = false;
    }
  }

  async function addChecked() {
    adding = true;
    addError = '';
    try {
      const done = await sendJSON<ImportResult>('POST', '/api/admin/people/import', { text: paste, dry_run: false });
      paste = '';
      preview = null;
      showToast(done.added.length === 1 ? `Added ${done.added[0]} to the list` : `Added ${countOf(done.added.length, 'person', 'people')} to the list`);
      await onreload();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) addError = errorText(err);
    } finally {
      adding = false;
    }
  }

  // The address being let in, so a double click sends one request.
  let lettingIn = $state('');

  async function letIn(r: Refusal) {
    if (lettingIn) return;
    lettingIn = r.email;
    try {
      await sendJSON<void>('POST', '/api/admin/people/let-in', { email: r.email });
      showToast(`Let ${r.email} in. They can sign in now.`);
      await onreload();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
    } finally {
      lettingIn = '';
    }
  }

  async function copyAddress() {
    try {
      await navigator.clipboard.writeText(origin);
      showToast('Copied the address');
    } catch {
      polite(`Copy did not work here. The address is ${origin}`);
      showToast('Copy did not work here. Select the address and copy it yourself.', 'error');
    }
  }

  async function confirm() {
    const target = pending;
    if (!target) return;
    busy = true;
    try {
      if (target.kind === 'remove') {
        await sendJSON<{ deleted: boolean }>('POST', '/api/admin/people/remove', { email: target.person.email });
        showToast(`Removed ${personLabel(target.person)} from the list`);
      } else if (target.role === 'student') {
        await sendJSON<void>('DELETE', `/api/admin/people/${target.person.id}`);
        showToast(`${personLabel(target.person)} is now a student`);
      } else {
        await sendJSON<unknown>('POST', '/api/admin/people', { email: target.person.email, role: target.role });
        showToast(`${personLabel(target.person)} is now an ${roleWord(target.role)}`);
      }
      await onreload();
    } catch (err) {
      if (!settingsRefused(err, onforbidden)) showToast(errorText(err), 'error');
    } finally {
      busy = false;
      pending = null;
    }
  }
</script>

<section class="section" aria-labelledby="list-heading">
  <h2 id="list-heading" tabindex="-1">The list</h2>
  <p class="intro muted">Only people on this list can sign in: students, organisers, admins and owners alike.</p>
  <p class="counts" aria-live="polite">
    <MonoDigits text={`${countOf(counts.on_list, 'person', 'people')} on the list, ${counts.signed_in} signed in, ${counts.never_came} never came.`} />
  </p>

  <div class="filters">
  <div class="field filter">
    <label for="people-filter">Find a person</label>
    <input id="people-filter" class="input" type="search" autocomplete="off" spellcheck="false" bind:value={filter} oninput={() => (peoplePage = 1)} />
  </div>
  <div class="field role-filter">
    <label for="people-role">Role</label>
    <select id="people-role" class="select" bind:value={roleFilter} onchange={() => (peoplePage = 1)}>
      {#each ROLE_CHOICES as c (c.value)}<option value={c.value}>{c.label}</option>{/each}
    </select>
  </div>
  </div>

  <div class="table-wrap people">
    <table class="table table-stack">
      <thead>
        <tr>
          <th scope="col">Name</th>
          <th scope="col">Email</th>
          <th scope="col">Role</th>
          <th scope="col">Last sign-in</th>
          <th scope="col"><span class="visually-hidden">Actions</span></th>
        </tr>
      </thead>
      <tbody>
        {#each view.rows as person (person.id)}
          {@const changeable = mayChange(viewer, person)}
          <tr>
            <th scope="row" class="name">
              {#if person.name.trim() !== ''}{person.name}{:else if person.last_login_at === null}<span class="muted">Not signed in yet</span>{:else}<span class="muted">No name</span>{/if}
            </th>
            <td class="email">{person.email}</td>
            <td class="role">
              {#if changeable && roles.includes(person.role)}
                <select class="select role-select" aria-label="Role for {personLabel(person)}" value={person.role} onchange={(e) => askRole(e, person)}>
                  {#each roles as r (r)}<option value={r}>{roleLabel(r)}</option>{/each}
                </select>
              {:else}
                {roleLabel(person.role)}
              {/if}
              {#if person.disabled}<span class="muted">, disabled</span>{/if}
            </td>
            <td class="num last">
              <span class="cell-label">Last sign-in</span>{#if person.last_login_at !== null}<MonoDigits text={formatDateTime(person.last_login_at)} />{:else}<span class="muted word">Never</span>{/if}
            </td>
            <td class="actions">
              {#if viewer.role === 'admin' || viewer.role === 'owner'}
                <button type="button" class="btn btn-quiet btn-compact" onclick={() => openSubmissions(person)}>Submissions</button>
              {/if}
              {#if exportAllowed}
                <button type="button" class="btn btn-quiet btn-compact" aria-label="Export data for {personLabel(person)}" onclick={() => openExport(person)}>
                  Export data
                </button>
              {/if}
              {#if person.locked}
                <span class="muted locked">Set in server configuration</span>
              {:else if changeable && !person.disabled}
                <button
                  type="button"
                  class="btn btn-quiet btn-danger-quiet btn-compact"
                  aria-label="Remove {personLabel(person)}"
                  onclick={() => (pending = { kind: 'remove', person })}
                >
                  Remove
                </button>
              {/if}
            </td>
          </tr>
        {:else}
          <tr>
            <td colspan="5" class="muted">{filter.trim() === '' && roleFilter === 'all' ? 'Nobody is on the list yet. Add people below.' : 'Nobody matches. Clear the search or choose All roles.'}</td>
          </tr>
        {/each}
      </tbody>
    </table>
  </div>
  {@render pager('people', 'list-heading', view)}
  {#if selectedPerson}
    {@const person = selectedPerson}
    <section class="section" aria-labelledby="history-heading">
      <h2 id="history-heading" tabindex="-1" bind:this={historyHeading}>Submissions for {personLabel(person)}</h2>
      <button type="button" class="btn btn-quiet" onclick={closeSubmissions}>Close submissions</button>
      {#if submissionsError}<p class="field-error" role="alert">{submissionsError}</p>{/if}
      {#if loadingSubmissions && personSubmissions.length === 0}
        <p class="muted">Loading submissions.</p>
      {:else if personSubmissions.length === 0}
        {#if !submissionsError}<p class="muted">No submissions yet.</p>{/if}
      {:else}
        <ul>
          {#each personSubmissions as item (item.id)}
            <li>
              {submissionWhere(item)}, {formatDateTime(item.created_at)}: {item.verdict || item.state}, {item.score} of {item.max_score} points
              <button
                type="button"
                class="btn btn-quiet btn-compact"
                aria-label="Code for {submissionWhere(item)}, {formatDateTime(item.created_at)}"
                onclick={() => openCode(item)}>Code</button
              >
            </li>
          {/each}
        </ul>
        {#if morePersonSubmissions}
          <button type="button" class="btn btn-secondary" disabled={loadingSubmissions} onclick={() => openSubmissions(person, personSubmissionPage + 1)}
            >Older submissions</button
          >
        {/if}
      {/if}
      {#if codeFor}
        <h3 tabindex="-1" bind:this={codeHeading}>Code for {submissionWhere(codeFor)}, {formatDateTime(codeFor.created_at)}</h3>
        <CodeView source={codeSource} spans={[]} label="Submitted code" />
      {/if}
    </section>
  {/if}
</section>

<section class="section" aria-labelledby="add-heading">
  <h2 id="add-heading">Add people</h2>
  <p class="intro muted">
    One email address, or a list pasted from a form or a spreadsheet: commas, spaces and new lines all separate addresses. Everyone added
    is a student; give a role on the list above.
  </p>
  <form class="add" novalidate onsubmit={check}>
    <div class="field">
      <label for="people-paste">Email addresses</label>
      <textarea
        id="people-paste"
        class="input paste"
        rows="4"
        spellcheck="false"
        bind:value={paste}
        oninput={() => (preview = null)}
        aria-required="true"
        aria-invalid={addError !== '' ? 'true' : undefined}
        aria-describedby={addError !== '' ? 'people-add-error' : undefined}
      ></textarea>
    </div>
    <button type="submit" class="btn btn-secondary submit" disabled={checking}>Check the addresses</button>
  </form>
  {#if addError !== ''}
    <p id="people-add-error" class="field-error form-error" role="alert">{addError}</p>
  {/if}
  {#if preview}
    <div class="preview" role="status">
      <p>
        <MonoDigits
          text={`${countOf(preview.added.length, 'new address', 'new addresses')}, ${preview.duplicates.length} already on the list, ${countOf(preview.invalid.length, 'is not an address', 'are not addresses')}.`}
        />
      </p>
      {#if preview.invalid.length > 0}<p class="muted small">Not an address: {preview.invalid.join(', ')}</p>{/if}
      {#if preview.duplicates.length > 0}<p class="muted small">Already on the list: {preview.duplicates.join(', ')}</p>{/if}
      {#if preview.added.length > 0}
        <button type="button" class="btn btn-primary" disabled={adding} onclick={addChecked}>
          Add {countOf(preview.added.length, 'person', 'people')}
        </button>
        <p class="muted small">
          Then send them this address: <span class="address">{origin}</span>.
          {runMode.mode === 'testing' ? 'They sign in with their email on the sign-in form.' : 'They sign in with Google using the email you added.'}
          <button type="button" class="btn btn-quiet btn-compact" onclick={copyAddress}>Copy address</button>
        </p>
      {/if}
    </div>
  {/if}
</section>

<section class="section" aria-labelledby="refused-heading">
  <h2 id="refused-heading" tabindex="-1">Refused sign-ins</h2>
  <p class="intro muted">Google accounts that tried to sign in and are not on the list, newest first. The most recent 500 are kept.</p>
  {#if refused.length > 0}
    <ul class="refused">
      {#each refusedView.rows as r (r.email)}
        <li>
          <span class="item">
            {r.email}
            <span class="muted small"><MonoDigits text={`${countOf(r.count, 'time')}, last ${formatDateTime(r.last_at)}`} /></span>
          </span>
          <button type="button" class="btn btn-secondary btn-compact" aria-label="Let {r.email} in" disabled={lettingIn === r.email} onclick={() => letIn(r)}>Let in</button>
        </li>
      {/each}
    </ul>
    {@render pager('refused', 'refused-heading', refusedView)}
  {:else}
    <p class="empty muted">Nobody has been refused.</p>
  {/if}
</section>

{#snippet pager(key: string, headingId: string, v: { page: number; pages: number; first: number; last: number }, total = key === 'people' ? shown.length : refused.length)}
  {#if v.pages > 1}
    <div class="pager">
      <p class="muted" aria-live="polite"><MonoDigits text={`Showing ${v.first} to ${v.last} of ${total}`} /></p>
      <button type="button" id="{key}-prev" class="btn btn-secondary btn-compact" disabled={v.page <= 1} onclick={() => turn(key, headingId, -1)}>Previous</button>
      <button type="button" id="{key}-next" class="btn btn-secondary btn-compact" disabled={v.page >= v.pages} onclick={() => turn(key, headingId, 1)}>Next</button>
    </div>
  {/if}
{/snippet}

<ConfirmDialog
  open={pending !== null}
  title={confirmCopy.title}
  body={confirmCopy.body}
  confirmLabel={confirmCopy.label}
  danger={pending?.kind === 'remove' || (pending?.kind === 'role' && pending.role === 'student')}
  {busy}
  onconfirm={confirm}
  oncancel={() => (pending = null)}
/>

<Dialog
  open={exportPerson !== null}
  onclose={closeExport}
  title={exportPerson ? `Export data for ${personLabel(exportPerson)}` : 'Export data'}
  kind="small"
  busy={exportBusy}
>
  {#if exportPerson}
    <form class="export-form" novalidate onsubmit={submitExport}>
      <fieldset class="export-group">
        <legend>Sections</legend>
        <div class="export-checks">
          {#each EXPORT_SECTIONS as sec (sec.id)}
            <label class="export-choice">
              <input type="checkbox" bind:checked={exportSections[sec.id]} />
              <span>{sec.label}</span>
            </label>
          {/each}
        </div>
      </fieldset>
      <fieldset class="export-group">
        <legend>Format</legend>
        <div class="export-checks">
          <label class="export-choice">
            <input type="radio" name="export-format" value="json" bind:group={exportFormat} />
            <span>JSON</span>
          </label>
          <label class="export-choice">
            <input type="radio" name="export-format" value="zip" bind:group={exportFormat} />
            <span>Zip of CSV and code files</span>
          </label>
        </div>
      </fieldset>
      <div class="field">
        <label for="export-reason">Reason</label>
        <textarea id="export-reason" class="input" rows="3" maxlength="500" bind:value={exportReason} aria-required="true" aria-describedby="export-reason-help"></textarea>
        <p id="export-reason-help" class="field-help">Recorded in the site audit. Confirm the person's identity before exporting.</p>
      </div>
      {#if exportError !== ''}<p class="field-error" role="alert">{exportError}</p>{/if}
      <div class="export-actions">
        <button type="submit" class="btn btn-primary" disabled={exportBusy}>Export data</button>
        <button type="button" class="btn btn-secondary" disabled={exportBusy} onclick={closeExport}>Cancel</button>
      </div>
    </form>
  {/if}
</Dialog>

<style>
  .counts {
    margin-top: var(--space-3);
  }

  .filters {
    display: flex;
    flex-wrap: wrap;
    align-items: end;
    gap: var(--space-3);
    margin-top: var(--space-4);
  }

  .filter {
    flex: 1 1 14rem;
    max-width: 24rem;
  }

  .role-filter {
    flex: 0 1 12rem;
  }

  .people {
    margin-top: var(--space-3);
  }

  .pager {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-3);
    margin-top: var(--space-3);
  }

  .pager p {
    margin-inline-end: auto;
  }

  .name {
    font-weight: 500;
    white-space: nowrap;
  }

  .email {
    white-space: nowrap;
  }

  .role-select {
    width: auto;
    min-width: 7rem;
  }

  .actions {
    width: 1%;
    white-space: nowrap;
    text-align: right;
  }

  /* Wraps rather than pushing the table past the page from 768 px. */
  .locked {
    display: inline-block;
    max-width: 9rem;
    font-size: var(--fs-0);
    white-space: normal;
    text-align: left;
  }

  .cell-label {
    display: none;
  }

  /* A word in a numeric column reads in the interface face. */
  .word,
  .cell-label {
    font-family: var(--font-ui);
  }

  .add {
    display: grid;
    gap: var(--space-3);
    max-width: var(--measure-form);
    margin-top: var(--space-4);
  }

  .add .submit {
    justify-self: start;
  }

  .paste {
    min-height: 6rem;
    resize: vertical;
  }

  .preview {
    display: grid;
    gap: var(--space-2);
    justify-items: start;
    max-width: var(--measure-form);
    margin-top: var(--space-4);
    padding: var(--space-3) var(--space-4);
    border: var(--rule) solid var(--act);
    background: var(--act-tint);
  }

  .address {
    overflow-wrap: anywhere;
    font-weight: 500;
  }

  .refused {
    max-width: var(--measure-narrow);
    margin-top: var(--space-3);
    padding: 0;
    list-style: none;
    border-top: var(--rule) solid var(--line);
  }

  .refused li {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-3);
    padding-block: var(--space-1);
    border-bottom: var(--rule) solid var(--line);
  }

  .item {
    display: grid;
    overflow-wrap: anywhere;
  }

  .empty {
    margin-top: var(--space-3);
  }

  .export-form {
    display: grid;
    gap: var(--space-3);
  }

  .export-group {
    border: 0;
    margin: 0;
    padding: 0;
  }

  .export-group legend {
    font-weight: 500;
    margin-bottom: var(--space-2);
  }

  .export-checks {
    display: grid;
    gap: var(--space-2);
  }

  .export-choice {
    display: flex;
    align-items: center;
    gap: var(--space-2);
    font-size: var(--fs-0);
  }

  .export-actions {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-3);
  }

  /* Tablets: the sign-in time, actions and the locked note wrap, so the table fits 720 px. */
  @media (768px <= width < 1024px) {
    .people .last,
    .people .actions {
      white-space: normal;
    }

    .role-select {
      min-width: 0;
    }
  }

  @media (width < 768px) {
    /* Stacked rows: name and role, then email, then the last sign-in and Remove. */
    .people tbody tr {
      grid-template-columns: minmax(0, 1fr) auto;
      grid-template-areas:
        'name role'
        'email email'
        'last actions';
      align-items: center;
    }

    .name {
      grid-area: name;
      white-space: normal;
    }

    .role {
      grid-area: role;
    }

    .email {
      grid-area: email;
      overflow-wrap: anywhere;
      white-space: normal;
      color: var(--ink-muted);
      font-size: var(--fs-0);
    }

    .last {
      grid-area: last;
      color: var(--ink-muted);
      font-size: var(--fs-0);
      white-space: normal;
    }

    .cell-label {
      display: inline;
      margin-inline-end: var(--space-1);
    }

    .actions {
      grid-area: actions;
      width: auto;
      white-space: normal;
      align-self: center;
    }
  }
</style>
