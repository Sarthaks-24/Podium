// @vitest-environment jsdom
// SEB sign-in page: uses .input styling and aria-invalid/aria-describedby,
// checks loadSession() before navigating so SEB is never trapped on /signin,
// and navigates to the contest once the session is active.
import { afterEach, describe, expect, it, vi } from 'vitest';
import { flushSync, mount, tick, unmount } from 'svelte';
import SEBLogin from './SEBLogin.svelte';
import { session } from '../lib/session.svelte';

let app: Record<string, unknown> | null = null;

function reply(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });
}

async function settle() {
  for (let i = 0; i < 6; i++) await tick();
  await new Promise((r) => setTimeout(r, 0));
  flushSync();
}

function type(input: HTMLInputElement, value: string) {
  input.value = value;
  input.dispatchEvent(new Event('input', { bubbles: true }));
  flushSync();
}

afterEach(() => {
  if (app) unmount(app);
  app = null;
  session.user = undefined;
  session.status = 'signed-out';
  window.history.replaceState(null, '', '/');
  document.body.innerHTML = '';
  vi.unstubAllGlobals();
});

describe('SEBLogin', () => {
  it('stays on the login page with an accessible error when loadSession fails after login', async () => {
    window.history.replaceState(null, '', '/seb/week-6/login');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/seb/week-6/login') return reply(200, { contest: 'week-6' });
      if (url === '/api/me') return reply(401, { error: { code: 'unauthenticated', message: 'Sign in first.' } });
      return reply(404, {});
    }));

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBLogin, { target, props: { slug: 'week-6' } });
    await settle();

    const email = target.querySelector<HTMLInputElement>('#seb-email')!;
    const password = target.querySelector<HTMLInputElement>('#seb-password')!;
    expect(email.classList.contains('input')).toBe(true);
    expect(password.classList.contains('input')).toBe(true);

    type(email, 'asha@college.edu');
    type(password, 'my-run-password');
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();

    expect(window.location.pathname).toBe('/seb/week-6/login');
    const alert = target.querySelector<HTMLElement>('#seb-login-error[role="alert"]');
    expect(alert?.textContent).toContain('Sign-in did not stay active');
    expect(email.getAttribute('aria-invalid')).toBe('true');
    expect(email.getAttribute('aria-describedby')).toBe('seb-login-error');
    expect(password.getAttribute('aria-invalid')).toBe('true');
    expect(password.getAttribute('aria-describedby')).toBe('seb-login-error');
  });

  it('navigates to the contest when login and loadSession both succeed', async () => {
    window.history.replaceState(null, '', '/seb/week-6/login');
    vi.stubGlobal('fetch', vi.fn(async (url: string) => {
      if (url === '/api/seb/week-6/login') return reply(200, { contest: 'week-6' });
      if (url === '/api/me') {
        return reply(200, {
          id: 7,
          email: 'asha@college.edu',
          name: 'Asha Rao',
          avatar_url: '',
          role: 'student',
          theme: '',
          verdicts: 'standard',
          editor_colours: 'night',
          theme_custom: null,
          leaderboards_hidden: false,
          keep_mode: 'nobody',
          remembered: false,
          seb_contest_id: 4,
        });
      }
      return reply(404, {});
    }));

    const target = document.createElement('div');
    document.body.append(target);
    app = mount(SEBLogin, { target, props: { slug: 'week-6' } });
    await settle();

    type(target.querySelector<HTMLInputElement>('#seb-email')!, 'asha@college.edu');
    type(target.querySelector<HTMLInputElement>('#seb-password')!, 'my-run-password');
    target.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
    await settle();

    expect(window.location.pathname).toBe('/contests/week-6');
    expect(target.querySelector('[role="alert"]')).toBeNull();
  });
});
