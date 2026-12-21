<!--
  SEBLogin: the sign-in page inside Safe Exam Browser (v3.0.0 stage C). The
  server serves it at /seb/:slug/login only to a request with a SEB user
  agent token; anyone else gets a plain page saying to use the contest page.
  The student types their college email and the run password they made on
  the contest page in their normal browser. POST /api/seb/:slug/login sets
  a session for this contest only, then the page goes to the contest. A
  refusal always reads the same, whatever was wrong; a wait (429 with
  retry_after_s) counts down before the button works again. No Google
  sign-in here: SEB has no other tabs and clears cookies on every launch.
  Props: slug, the contest's slug from the path.
-->
<script lang="ts">
  import { onDestroy, onMount } from 'svelte';
  import PageHeader from '../components/PageHeader.svelte';
  import { ApiError, errorText, sendJSON } from '../lib/api';
  import { setTitle } from '../lib/head';
  import { navigate } from '../lib/router.svelte';
  import { routeTitle } from '../lib/routing';
  import { loadSession, session } from '../lib/session.svelte';

  let { slug }: { slug: string } = $props();

  let email = $state('');
  let password = $state('');
  let busy = $state(false);
  let error = $state('');
  let waitLeft = $state(0);
  const waited = $derived(waitLeft > 0);
  let timer: ReturnType<typeof setInterval> | null = null;

  onMount(() => setTitle(routeTitle('seb-login')));
  onDestroy(() => {
    if (timer) clearInterval(timer);
  });

  function startWait(seconds: number) {
    waitLeft = seconds;
    if (timer) clearInterval(timer);
    timer = setInterval(() => {
      waitLeft -= 1;
      if (waitLeft <= 0 && timer) {
        clearInterval(timer);
        timer = null;
      }
    }, 1000);
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (busy || waitLeft > 0) return;
    busy = true;
    error = '';
    try {
      await sendJSON<{ contest: string }>('POST', `/api/seb/${encodeURIComponent(slug)}/login`, { email: email.trim(), password });
      password = '';
      const err = await loadSession();
      if (err || session.status !== 'signed-in') {
        error = err ? errorText(err) : 'Sign-in did not stay active. Try again, or ask room staff.';
        return;
      }
      navigate(`/contests/${encodeURIComponent(slug)}`, { replace: true });
    } catch (err) {
      error = errorText(err);
      if (err instanceof ApiError && err.retryAfter) startWait(err.retryAfter);
    } finally {
      busy = false;
    }
  }
</script>

<div class="seb-login">
  <PageHeader title="Sign in to this exam" />
  <p class="lead">Type your college email and the run password you made on the contest page in your normal browser.</p>
  <form class="form" onsubmit={submit} novalidate>
    <div class="field">
      <label for="seb-email">College email</label>
      <input
        id="seb-email"
        class="input"
        type="email"
        autocomplete="username"
        required
        bind:value={email}
        aria-invalid={error ? 'true' : undefined}
        aria-describedby={error ? 'seb-login-error' : undefined}
      />
    </div>
    <div class="field">
      <label for="seb-password">Run password</label>
      <input
        id="seb-password"
        class="input"
        type="password"
        autocomplete="off"
        required
        bind:value={password}
        aria-invalid={error ? 'true' : undefined}
        aria-describedby={error ? 'seb-login-error' : undefined}
      />
    </div>
    {#if error}<p id="seb-login-error" class="field-error" role="alert">{error}</p>{/if}
    <p>
      <button class="btn btn-primary" type="submit" disabled={busy || waitLeft > 0 || email.trim() === '' || password === ''}>Sign in</button>
    </p>
    <p class="visually-hidden" role="status" aria-live="polite">{waited ? 'Wait before you try again.' : ''}</p>
    <p class="muted small">
      {#if waitLeft > 0}You can try again in <span class="mono">{waitLeft} s</span>.{:else}Forgot it? Make a new run password on the contest page in your normal browser, then type the new one here.{/if}
    </p>
  </form>
</div>

<style>
  .seb-login {
    max-width: var(--measure-narrow);
    padding-top: var(--space-7);
  }

  .lead {
    margin-top: var(--space-3);
    color: var(--ink-muted);
  }

  .form {
    display: grid;
    gap: var(--space-4);
    margin-top: var(--space-5);
  }

  .field {
    display: grid;
    gap: var(--space-1);
  }
</style>
