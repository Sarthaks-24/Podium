/**
 * Safe Exam Browser state for the staff exam page (v3.0.0 stage E): the
 * shapes of GET /api/admin/contests/:id/seb, and the one table that turns a
 * student's latest run into a stuck reason with its fix (V300-28). Staff copy
 * says "heartbeats stopped", never "quit" or "left" (V300-43).
 */

/** One student's latest Safe Exam Browser run, with no secret in it. */
export interface SEBRun {
  user_id: number;
  name: string;
  email: string;
  made_at: number;
  used_at: number | null;
  ended_at: number | null;
  /** True when an unused run password waits; staff can reveal it. */
  has_password: boolean;
  key_unverified: boolean;
  seb_version: string;
  /** True when the exam session had an event stream within the grace. */
  live: boolean;
  /** When the exam session last had an event stream, or null when unknown. */
  last_seen_at: number | null;
  /** Seconds this student's email must wait before the next SEB sign-in. */
  login_wait_s: number;
  /** Relaunches used and allowed (V300-85). */
  reconnects_used: number;
  reconnect_limit: number;
}

/** One SEB flag about a student. */
export interface SEBFlag {
  id: number;
  user_id: number | null;
  name: string;
  email: string;
  kind: string;
  detail: string;
  created_at: number;
  state: 'pending' | 'approved' | 'declined';
}

/** GET /api/admin/contests/:id/seb. */
export interface SEBOverview {
  seb_required: boolean;
  turned_off: boolean;
  settings_version: number;
  runs: SEBRun[];
  key_unverified: number;
  flags: SEBFlag[];
  outside_seb: number;
}

/** What a stuck row says, and the fix button it offers. */
export interface Stuck {
  reason: string;
  fix: 'reveal' | 'browser-mode' | null;
  /** True when the student is out of reconnects and staff can give one more. */
  raise?: boolean;
}

/** Ten minutes: a run password that long unused is worth a look. */
export const UNUSED_FOR_MS = 10 * 60_000;

/**
 * The stuck reason for a run, or null when nothing needs staff. This is the
 * one table (V300-28): reasons are derived here and nowhere else.
 */
export function stuckReason(run: SEBRun, now: number, formatTime: (ms: number) => string): Stuck | null {
  if (run.ended_at !== null) return null;
  if (run.used_at === null) {
    if (run.reconnects_used >= run.reconnect_limit) {
      return { reason: `Reconnects used up, ${run.reconnects_used} of ${run.reconnect_limit}. The student sees Ask room staff.`, fix: 'browser-mode', raise: true };
    }
    if (run.login_wait_s > 0) return { reason: `Sign-in failed several times. Next try in ${run.login_wait_s} s.`, fix: 'reveal' };
    if (now - run.made_at >= UNUSED_FOR_MS) return { reason: 'Run password made, Safe Exam Browser never signed in.', fix: 'browser-mode' };
    return null;
  }
  if (!run.live && run.last_seen_at !== null) return { reason: `Heartbeats stopped at ${formatTime(run.last_seen_at)}.`, fix: 'browser-mode' };
  return null;
}

/** The plain label for a SEB flag kind. */
export function sebFlagText(kind: string): string {
  switch (kind) {
    case 'seb_second_login':
      return 'Second sign-in from another device';
    case 'seb_relaunch_no_pin':
      return 'Signed in again during the exam';
    case 'seb_environment':
      return 'Safe Exam Browser key did not match';
    case 'seb_not_in_seb':
      return 'Sign-in page opened outside Safe Exam Browser';
    default:
      return kind;
  }
}

/** One sentence of state for the top of the staff SEB section. */
export function sebStateLine(o: Pick<SEBOverview, 'runs' | 'key_unverified'>, browserMode: number): string {
  const inSEB = o.runs.filter((r) => r.used_at !== null && r.ended_at === null).length;
  const parts = [`${inSEB} signed in to Safe Exam Browser`, `${browserMode} in browser mode`];
  if (o.key_unverified > 0) parts.push(`${o.key_unverified} key unverified`);
  return `${parts.join(', ')}.`;
}

/**
 * The `sebs://` link that opens Safe Exam Browser and fetches the contest file
 * once with the student's file token (V300-77). The token is the only secret in
 * it; students never download the file themselves.
 */
export function sebOpenLink(host: string, slug: string, token: string): string {
  return `sebs://${host}/seb/${encodeURIComponent(slug)}/file/${encodeURIComponent(token)}/contest.seb`;
}

/** GET /api/contests/:slug/seb/exit: what the student's plain exit box shows. */
export interface SEBExitInfo {
  /** True after submit, time up or contest over. */
  plain: boolean;
  secrets_gone: boolean;
}

/** The SSE events that change the staff Safe Exam Browser panel and its stuck list. */
export const SEB_STAFF_EVENTS = ['seb_reconnect', 'seb_flag'] as const;

/** True when a staff SEB event names this contest (by its numeric id). */
export function sebEventForContest(data: unknown, id: string): boolean {
  if (typeof data !== 'object' || data === null) return false;
  const n = (data as { contest_id?: unknown }).contest_id;
  return typeof n === 'number' && String(n) === id;
}

// Student SEB screens (v3.0.0 stage H3, V300-94, F2, F3, F4).

/** Student's own run and reconnect state from GET /api/contests/:slug/seb/run. */
export interface SEBStudentRun {
  run: {
    made_at: number;
    file_token?: string;
    file_token_expires_at?: number;
    file_used?: boolean;
    file_expired?: boolean;
  } | null;
  reconnects_used?: number;
  reconnect_limit?: number;
  signed_in?: boolean;
}

/**
 * The one screen state for a student on a Safe Exam Browser contest (V300-94):
 * - 'browser-start': normal browser, contest upcoming or ready (not started)
 * - 'browser-rejoin': normal browser, exam running (rejoin path, F2)
 * - 'browser-done': normal browser, ended early, time up, or contest over
 * - 'seb-start': inside SEB, contest upcoming or ready (honour code + Start)
 * - 'seb-exam': inside SEB, exam running (workspace, submit or stay)
 * - 'seb-exit': inside SEB, ended early, time up, or contest over (plain exit)
 */
export type SEBStudentScreen =
  | 'browser-start'
  | 'browser-rejoin'
  | 'browser-done'
  | 'seb-start'
  | 'seb-exam'
  | 'seb-exit';

/** Picks the single screen state for a student on a SEB-required contest. */
export function sebStudentScreen(
  phase: 'upcoming' | 'ready' | 'during' | 'after',
  inSEB: boolean,
  endedEarly: boolean,
): SEBStudentScreen {
  const over = phase === 'after' || endedEarly;
  if (inSEB) {
    if (over) return 'seb-exit';
    return phase === 'during' ? 'seb-exam' : 'seb-start';
  }
  if (over) return 'browser-done';
  return phase === 'during' ? 'browser-rejoin' : 'browser-start';
}

/** Remaining reconnects, clamped to 0..limit. */
export function sebReconnectsLeft(used: number, limit: number): number {
  return Math.max(0, limit - used);
}

/** Plain status line for a student's remaining reconnects (V300-94). */
export function sebReconnectsLine(used: number, limit: number): string {
  const left = sebReconnectsLeft(used, limit);
  if (left === 0) return `0 of ${limit} reconnects left. Ask room staff.`;
  return `${left} of ${limit} reconnects left.`;
}

/** State of a student's one-use Safe Exam Browser link (F4). */
export type SEBLinkState = 'none' | 'open' | 'used' | 'expired';

/** Classifies the student's current run link at `now` (Unix ms). */
export function sebLinkState(run: SEBStudentRun['run'], now: number): SEBLinkState {
  if (!run) return 'none';
  if (run.file_token && (run.file_token_expires_at ?? 0) > now) return 'open';
  if (run.file_used) return 'used';
  if (run.file_expired || ((run.file_token_expires_at ?? 0) > 0 && (run.file_token_expires_at ?? 0) <= now)) return 'expired';
  // A waiting run password with no active token and no flag (for example after
  // SEB fetched the file and the page reloaded) reads as used.
  return 'used';
}
