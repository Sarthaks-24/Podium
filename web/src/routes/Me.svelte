<!--
  Me: the /me page (v4 M1), the signed-in person's own profile, for every
  role and for nobody else. Top: the Google picture (the first image in
  the product, never sent a referrer) with the person's initials while it
  loads or when it fails, the name, then email, role, member since and
  last sign-in (GET /api/me/profile). Then Your contests (v4 M2, GET
  /api/me/contests): each one entered, with its date, score and place (none
  while the contest shows students a frozen board). Once every window of a
  contest is over, its row also lists Problems to finish, each with a practice
  link, and a link to the editorial when it is published. Below: the theme and colours
  (ThemePicker, the same control as the account menu's dialog) and the
  code editor's preferences (EditorSettingsFields, the same fields as the
  workspace's Settings), which are kept on this device. A student also
  sees Leaderboards (v2.2.0): one tick that hides them from the battles and
  contest points boards (PUT /api/me/leaderboards). Takes no props.
-->
<script lang="ts">
  import { onMount } from 'svelte';
  import EditorSettingsFields from '../components/EditorSettingsFields.svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import PageState from '../components/PageState.svelte';
  import ThemePicker from '../components/ThemePicker.svelte';
  import { errorText, getJSON, sendJSON } from '../lib/api';
  import { FONT_SIZES, draftStorage, readEditorPrefs, writeEditorPrefs, type EditorPrefs } from '../lib/drafts';
  import MonoDigits from '../components/MonoDigits.svelte';
  import { studentStateWord, type ContestState } from '../lib/contests';
  import { formatDateTime, roleLabel, scoreParts } from '../lib/format';
  import { ordinal } from '../lib/problems';
  import { setTitle } from '../lib/head';
  import { loader } from '../lib/loader.svelte';
  import { routeTitle } from '../lib/routing';
  import { displayName, session } from '../lib/session.svelte';
  import { showToast } from '../lib/toast.svelte';

  interface Profile {
    member_since: number;
    last_sign_in: number;
  }

  const user = $derived(session.user!);
  let profile = $state<Profile | null>(null);
  const page = loader(
    () => getJSON<Profile>('/api/me/profile'),
    (p) => (profile = p),
  );

  // The picture shows only once it has loaded; until then, or if it fails, the initials do.
  let pictureLoaded = $state(false);
  let pictureFailed = $state(false);
  const initials = $derived(
    displayName(user)
      .split(/[\s@._-]+/)
      .filter(Boolean)
      .slice(0, 2)
      .map((w) => w[0].toUpperCase())
      .join(''),
  );

  const storage = draftStorage();
  let editor = $state<EditorPrefs>(readEditorPrefs(storage, session.user!.id));
  function changeEditor(next: Partial<EditorPrefs>) {
    editor = { ...editor, ...next };
    writeEditorPrefs(storage, editor, user.id);
  }

  // Your contests (v4 M2): the place is absent while the contest shows students a frozen board.
  interface MyContest {
    slug: string;
    title: string;
    starts_at: number;
    state: ContestState;
    score: number;
    max_score: number;
    place?: number;
    of?: number;
    // Older servers send neither of these two.
    to_finish?: ToFinish[];
    editorial?: boolean;
  }
  interface ToFinish {
    label: string;
    title: string;
    score: number;
    max: number;
    can_practice: boolean;
  }
  let entered = $state<MyContest[]>([]);
  const contestsPage = loader(
    () => getJSON<{ contests: MyContest[] }>('/api/me/contests'),
    (d) => (entered = d.contests ?? []),
  );

  // Leaderboards (v2.2.0): staying off them covers the battles and the contest points boards.
  let hideBusy = $state(false);
  async function setHidden(hidden: boolean) {
    if (hideBusy) return;
    hideBusy = true;
    try {
      const saved = await sendJSON<{ hidden: boolean }>('PUT', '/api/me/leaderboards', { hidden });
      if (session.user) session.user = { ...session.user, leaderboards_hidden: saved.hidden };
      showToast(saved.hidden ? 'You are hidden from leaderboards' : 'You show on leaderboards');
    } catch (e) {
      showToast(errorText(e), 'error');
    } finally {
      hideBusy = false;
    }
  }

  onMount(() => {
    setTitle(routeTitle('me'));
    void page.load();
    void contestsPage.load();
    return () => {
      page.stop();
      contestsPage.stop();
    };
  });
</script>

<PageHeader title="Your profile" />

<section class="who" aria-labelledby="who-name">
  <div class="avatar" aria-hidden="true">
    {#if !pictureLoaded}<span class="initials">{initials}</span>{/if}
    {#if user.avatar_url && !pictureFailed}
      <img
        src={user.avatar_url}
        alt=""
        width="48"
        height="48"
        referrerpolicy="no-referrer"
        class:hidden={!pictureLoaded}
        onload={() => (pictureLoaded = true)}
        onerror={() => (pictureFailed = true)}
      />
    {/if}
  </div>
  <div class="facts">
    <h2 id="who-name" class="name">{displayName(user)}</h2>
    <dl>
      <dt>Email</dt>
      <dd>{user.email}</dd>
      <dt>Role</dt>
      <dd>{roleLabel(user.role)}</dd>
      {#if profile}
        <dt>Member since</dt>
        <dd>{formatDateTime(profile.member_since)}</dd>
        <dt>Last sign-in</dt>
        <dd>{profile.last_sign_in ? formatDateTime(profile.last_sign_in) : 'Not yet'}</dd>
      {/if}
    </dl>
    {#if page.state === 'loading'}
      <PageState kind="loading" message="Loading your dates" />
    {:else if page.state !== 'ready'}
      <PageState kind="error" message="Your member and sign-in dates could not load." onretry={() => void page.load()} />
    {/if}
  </div>
</section>

<section class="prefs" aria-labelledby="contests-heading">
  <h2 id="contests-heading">Your contests</h2>
  {#if contestsPage.state === 'loading'}
    <PageState kind="loading" message="Loading your contests" shape="rows" />
  {:else if contestsPage.state !== 'ready'}
    <PageState kind="error" message="Your contests could not load." onretry={() => void contestsPage.load()} />
  {:else if entered.length === 0}
    <p class="muted">No contests yet. A contest you start shows here with your score and place.</p>
  {:else}
    <ul class="entered">
      {#each entered as c (c.slug)}
        <li>
          <a class="title" href="/contests/{encodeURIComponent(c.slug)}">{c.title}</a>
          <span class="meta">
            <span>{formatDateTime(c.starts_at)}</span>
            {#if c.state === 'live' || c.state === 'frozen' || c.state === 'upcoming'}<span>{studentStateWord(c.state)}</span>{/if}
            <span>Score <MonoDigits parts={scoreParts(c.score, c.max_score)} /></span>
            <span>{c.place && c.of ? `${ordinal(c.place)} of ${c.of}` : 'Place not shown yet'}</span>
            {#if c.editorial}<a href="/contests/{encodeURIComponent(c.slug)}">Read the editorial</a>{/if}
          </span>
          {#if c.to_finish?.length}
            <div class="finish">
              <p class="finish-title">Problems to finish</p>
              <ul aria-label="Problems to finish in {c.title}">
                {#each c.to_finish as p (p.label)}
                  <li>
                    {#if p.can_practice}
                      <a href="/contests/{encodeURIComponent(c.slug)}/problems/{encodeURIComponent(p.label)}">Practice {p.label}. {p.title}</a>
                    {:else if c.state === 'practice'}
                      <span>{p.label}. {p.title}</span>
                    {:else}
                      <a href="/contests/{encodeURIComponent(c.slug)}/problems/{encodeURIComponent(p.label)}">Read {p.label}. {p.title}</a>
                    {/if}
                    <span class="meta"><MonoDigits parts={scoreParts(p.score, p.max)} /></span>
                    {#if !p.can_practice && c.state === 'practice'}
                      <span class="meta">Practice closed: this problem changed after the contest</span>
                    {/if}
                  </li>
                {/each}
              </ul>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}
</section>

{#if user.role === 'student'}
  <section class="prefs" aria-labelledby="boards-heading">
    <h2 id="boards-heading">Leaderboards</h2>
    <label class="choice">
      <input
        type="checkbox"
        checked={user.leaderboards_hidden}
        aria-disabled={hideBusy ? 'true' : undefined}
        aria-describedby="boards-help"
        onchange={(e) => void setHidden(e.currentTarget.checked)}
      />
      Hide me from leaderboards
    </label>
    <p id="boards-help" class="muted small">Applies to the battles leaderboard and the contest points leaderboard. You still see your own rating and points.</p>
  </section>
{/if}

<section class="prefs" aria-labelledby="theme-heading">
  <h2 id="theme-heading">Theme and colours</h2>
  <p class="muted small">Saved with your account, so they follow you to any computer.</p>
  <div class="picker"><ThemePicker /></div>
</section>

<section class="prefs" aria-labelledby="editor-heading">
  <h2 id="editor-heading">Code editor</h2>
  <p class="muted small">Kept on this device, like the editor's own Settings.</p>
  <div class="fields">
    <EditorSettingsFields
      fontSize={editor.fontSize}
      sizes={FONT_SIZES}
      tabSize={editor.tabSize}
      wrap={editor.wrap}
      tabMovesFocus={editor.tabMovesFocus}
      lineHeight={editor.lineHeight}
      cursorBlink={editor.cursorBlink}
      idPrefix="me"
      onchange={changeEditor}
    />
  </div>
</section>

<style>
  .who {
    display: flex;
    align-items: flex-start;
    gap: var(--space-4);
    max-width: var(--measure-form);
    margin-top: var(--space-5);
  }

  /* One size: the picture or the initials sit in the same 48 px square. */
  .avatar {
    position: relative;
    display: grid;
    flex: none;
    place-items: center;
    width: var(--space-7);
    height: var(--space-7);
    overflow: hidden;
    border-radius: 50%;
    background: var(--surface-2);
    color: var(--ink);
    font-weight: 600;
  }

  .avatar img {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    object-fit: cover;
  }

  .avatar img.hidden {
    visibility: hidden;
  }

  .facts {
    min-width: 0;
  }

  .name {
    font-size: var(--fs-3);
    overflow-wrap: anywhere;
  }

  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--space-1) var(--space-4);
    margin-top: var(--space-3);
  }

  dt {
    color: var(--ink-muted);
  }

  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }

  .prefs {
    max-width: var(--measure-form);
    margin-top: var(--space-7);
    padding-top: var(--space-5);
    border-top: var(--rule) solid var(--line);
  }

  .prefs h2 {
    font-size: var(--fs-2);
  }

  .picker,
  .fields {
    display: grid;
    gap: var(--space-3);
    margin-top: var(--space-4);
  }

  .entered {
    margin-top: var(--space-3);
    padding: 0;
    list-style: none;
    border-top: var(--rule) solid var(--line);
  }

  .entered li {
    display: grid;
    gap: var(--space-1);
    padding-block: var(--space-3);
    border-bottom: var(--rule) solid var(--line);
  }

  .entered .title {
    font-weight: 600;
    overflow-wrap: anywhere;
  }

  .meta {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-1) var(--space-4);
    color: var(--ink-muted);
    font-size: var(--fs-0);
    font-variant-numeric: tabular-nums;
  }

  .finish {
    display: grid;
    gap: var(--space-1);
    margin-top: var(--space-2);
  }

  .finish-title {
    color: var(--ink-muted);
    font-size: var(--fs-0);
  }

  .finish ul {
    display: grid;
    gap: var(--space-1);
    margin: 0;
    padding: 0;
    list-style: none;
  }

  .entered .finish li {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-1) var(--space-4);
    padding-block: 0;
    border-bottom: 0;
  }

  .choice {
    display: inline-flex;
    align-items: baseline;
    gap: var(--space-2);
    margin-top: var(--space-3);
  }

  /* Short choices: a select as wide as the column reads as a text field. */
  .fields {
    max-width: 20rem;
  }
</style>
