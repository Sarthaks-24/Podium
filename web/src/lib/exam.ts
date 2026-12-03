/**
 * Exam mode in the page (V225-10, V225-27), loaded only when a contest is
 * in exam mode so it stays out of the student's first load. It posts each
 * full-screen exit to the server at once with its own client id and resends
 * the same id until the server answers, so a flaky connection never counts
 * an exit twice or loses one. It blocks the dev tools keys and the context
 * menu, and posts one sign for each blocked press; a sign is a hint for the
 * organiser, never proof, and never ends an attempt.
 */
import { ApiError, sendJSON } from './api';

/** What the server answers to an exit. */
export interface ExitAnswer {
  exits: number;
  allowed: number;
  ended: boolean;
}

/** How long to wait before resending an exit nobody answered, in ms. */
export const RESEND_MS = 2_000;

const windowId = typeof crypto !== 'undefined' && crypto.randomUUID ? crypto.randomUUID() : String(Math.random()).slice(2);

/** True for the keys that open the browser's developer tools. */
export function isDevToolsKey(e: Pick<KeyboardEvent, 'key' | 'code' | 'ctrlKey' | 'metaKey' | 'shiftKey' | 'altKey'>): boolean {
  if (e.key === 'F12') return true;
  const mod = e.ctrlKey || e.metaKey;
  if (!mod) return false;
  const k = e.code;
  if (e.shiftKey || e.altKey) return k === 'KeyI' || k === 'KeyJ' || k === 'KeyC';
  return k === 'KeyU';
}

/**
 * Starts watching: calls `onexit` with each answer, blocks the dev tools
 * keys. Returns the function that stops it and drops any unanswered resend.
 */
export function watchExam(api: string, onexit: (a: ExitAnswer) => void): () => void {
  let stopped = false;
  const sign = () => {
    sendJSON('POST', `${api}/exam/sign`, { kind: 'devtools_key', window_id: windowId }).catch(() => undefined);
  };
  const post = async (body: { client_id: string; window_id: string; client_at: number }) => {
    while (!stopped) {
      try {
        const answer = await sendJSON<ExitAnswer>('POST', `${api}/exam/exit`, body);
        if (!stopped && answer) onexit(answer);
        return;
      } catch (e) {
        if (e instanceof ApiError && e.status >= 400 && e.status < 500) return;
        await new Promise((r) => setTimeout(r, RESEND_MS));
      }
    }
  };
  const onFullscreen = () => {
    if (document.fullscreenElement) return;
    void post({ client_id: crypto.randomUUID(), window_id: windowId, client_at: Date.now() });
  };
  const onKey = (e: KeyboardEvent) => {
    if (!isDevToolsKey(e)) return;
    e.preventDefault();
    sign();
  };
  const onMenu = (e: Event) => {
    e.preventDefault();
    sign();
  };
  document.addEventListener('fullscreenchange', onFullscreen);
  window.addEventListener('keydown', onKey, true);
  document.addEventListener('contextmenu', onMenu);
  return () => {
    stopped = true;
    document.removeEventListener('fullscreenchange', onFullscreen);
    window.removeEventListener('keydown', onKey, true);
    document.removeEventListener('contextmenu', onMenu);
  };
}
