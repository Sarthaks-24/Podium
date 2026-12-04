/**
 * Exam mode in the page (V225-10, V225-27), loaded only when a contest is
 * in exam mode so it stays out of the student's first load. It posts each
 * full-screen exit to the server at once with its own client id and resends
 * the same id until the server answers, so a flaky connection never counts
 * an exit twice or loses one. It blocks the dev tools keys and the context
 * menu, and posts one sign for each blocked press; a sign is a hint for the
 * organiser, never proof, and never ends an attempt.
 */
import { ApiError, sendJSON, setExamWindow } from './api';

/** What the server answers to an exit. */
export interface ExitAnswer {
  exits: number;
  allowed: number;
  ended: boolean;
}

/** How long to wait before resending an exit nobody answered, in ms. */
export const RESEND_MS = 2_000;

let windowId = '';
let channel: BroadcastChannel | null = null;
let windowReady: Promise<unknown> = Promise.resolve();
let windowGen = 0;
let windowCancel: (() => void) | null = null;

const newId = () => (typeof crypto !== 'undefined' && crypto.randomUUID ? crypto.randomUUID() : String(Math.random()).slice(2));

/** How long a new tab waits for another tab to say it has the same window id, in ms. */
export const PING_MS = 150;

/**
 * Gives this tab its window id (V225-36): kept in sessionStorage across
 * reloads, renewed when another open tab of the same contest answers with
 * the same id (sessionStorage is copied when a tab is duplicated). Then every
 * request carries it, and it is claimed without taking over.
 */
export function openWindow(api: string, slug: string): Promise<boolean> {
  windowCancel?.();
  windowCancel = null;
  const gen = ++windowGen;
  const run = openWindowInner(api, slug, gen);
  windowReady = run.catch(() => false);
  return run;
}

async function openWindowInner(api: string, slug: string, gen: number): Promise<boolean> {
  const key = `podium-exam-window:${slug}`;
  let id = '';
  try {
    id = sessionStorage.getItem(key) || '';
  } catch {
    // storage blocked: the id lives for this page only
  }
  channel?.close();
  channel = typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(`podium-exam-${slug}`);
  let ready = false;
  let onPong: (() => void) | null = null;
  const ch = channel;
  if (ch) {
    ch.onmessage = (e: MessageEvent) => {
      if (ready && e.data?.ping === windowId) ch.postMessage({ pong: windowId });
      if (e.data?.pong === id) onPong?.();
    };
    if (id) {
      const taken = await new Promise<boolean>((resolve) => {
        const timer = setTimeout(() => resolve(false), PING_MS);
        onPong = () => {
          clearTimeout(timer);
          resolve(true);
        };
        ch.postMessage({ ping: id });
      });
      if (taken) id = '';
    }
  }
  if (gen !== windowGen) return true;
  if (!id) id = newId();
  try {
    sessionStorage.setItem(key, id);
  } catch {
    // see above
  }
  windowId = id;
  ready = true;
  setExamWindow(id);
  while (gen === windowGen) {
    try {
      return await claimWindow(api, false);
    } catch (e) {
      if (e instanceof ApiError && e.status >= 400 && e.status < 500) throw e;
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, RESEND_MS);
        windowCancel = () => {
          clearTimeout(timer);
          resolve();
        };
      });
      windowCancel = null;
    }
  }
  return true;
}

/** Asks the server whether this window is the current one; take over makes it so. */
export async function claimWindow(api: string, takeOver: boolean): Promise<boolean> {
  try {
    await sendJSON('POST', `${api}/exam/window`, { window_id: windowId, take_over: takeOver });
    return true;
  } catch (e) {
    if (e instanceof ApiError && e.status === 409) return false;
    throw e;
  }
}

/** Stops sending the window id, when the exam layer goes away. */
export function closeWindow(): void {
  windowGen++;
  windowCancel?.();
  windowCancel = null;
  channel?.close();
  channel = null;
  setExamWindow('');
}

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
 * Starts watching: calls `onexit` with each answer, calls `onhidden` when
 * the page is hidden while still in full screen (V225-53), and blocks the
 * dev tools keys. Returns the function that stops it and drops any
 * unanswered resend.
 */
export function watchExam(api: string, onexit: (a: ExitAnswer) => void, onhidden?: () => void): () => void {
  let stopped = false;
  const sign = () => {
    sendJSON('POST', `${api}/exam/sign`, { kind: 'devtools_key', window_id: windowId }).catch(() => undefined);
  };
  const post = async (clientId: string, clientAt: number) => {
    await windowReady;
    const body = { client_id: clientId, window_id: windowId, client_at: clientAt };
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
  // Leaving full screen or hiding the page (another desktop, another tab, a
  // minimised window) is one exit; it ends only when the page is back in
  // full screen and visible, so doing both at once counts once.
  let away = !document.fullscreenElement || document.hidden;
  const onLeave = () => {
    const out = !document.fullscreenElement || document.hidden;
    if (!out) {
      away = false;
      return;
    }
    if (away) return;
    away = true;
    if (document.hidden && document.fullscreenElement) onhidden?.();
    void post(newId(), Date.now());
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
  document.addEventListener('fullscreenchange', onLeave);
  document.addEventListener('visibilitychange', onLeave);
  window.addEventListener('keydown', onKey, true);
  document.addEventListener('contextmenu', onMenu);
  return () => {
    stopped = true;
    document.removeEventListener('fullscreenchange', onLeave);
    document.removeEventListener('visibilitychange', onLeave);
    window.removeEventListener('keydown', onKey, true);
    document.removeEventListener('contextmenu', onMenu);
  };
}
