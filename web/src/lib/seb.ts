/**
 * Safe Exam Browser state for the staff exam page (v3.0.0 stages E and H4):
 * the shapes of GET /api/admin/contests/:id/seb, the one table that turns a
 * student's latest run into a stuck reason with its fix (V300-28), and the
 * unified staff dashboard status, needs-attention and sorting rules (V300-93).
 * Staff copy uses plain words: "No signal since" (never "heartbeats", "quit"
 * or "left") and "Safe Exam Browser settings do not match" (never "Config Key").
 */
import type { BadgeTone } from './badges';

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
  auto?: boolean;
  reviewed_by?: number | null;
  reviewed_at?: number | null;
  reason?: string;
}

/** One open SEB waiver (per-student browser mode) returned in SEBOverview. */
export interface SEBWaiver {
  id: number;
  user_id: number | null;
  name: string;
  email: string;
  granted_by: number | null;
  granted_at: number;
  reason: string;
}

/** GET /api/admin/contests/:id/seb. */
export interface SEBOverview {
  seb_required: boolean;
  turned_off: boolean;
  settings_version: number;
  waivers?: SEBWaiver[];
  runs: SEBRun[];
  key_unverified: number;
  flags: SEBFlag[];
  outside_seb: number;
  master_confirmed_at?: number | null;
  master_confirmed_by?: string;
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
  if (!run.live && run.last_seen_at !== null) return { reason: `No signal since ${formatTime(run.last_seen_at)}.`, fix: 'browser-mode' };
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
      return 'Safe Exam Browser settings do not match';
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
  if (o.key_unverified > 0) parts.push(`${o.key_unverified} with mismatched settings`);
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

// Staff exam dashboard (H4, V300-93).

/** Five minutes: a recent full-screen exit still shows under needs attention. */
export const RECENT_EXIT_MS = 5 * 60_000;

/** One student row on the unified staff exam page (exam attempt + latest SEB run). */
export interface ExamStudentRow {
  user_id: number;
  name: string;
  email: string;
  state: 'not_started' | 'in' | 'ended_early' | 'banned' | 'finished';
  exits: number;
  allowed: number;
  last_exit_at: number;
  signs: number;
  ended: boolean;
  ended_at: number;
  exempt: boolean;
  seb_browser_mode: boolean;
  run: SEBRun | null;
  pending_flags: number;
}

/** One row in the merged Flags table (exam side-panel flags and SEB flags). */
export interface UnifiedFlag {
  key: string;
  source: 'exam' | 'seb';
  id: number;
  user_id: number | null;
  name: string;
  email: string;
  at: number;
  what: string;
  detail: string;
  state: 'pending' | 'approved' | 'declined';
  auto: boolean;
  reviewer: string;
  reason: string;
  cap_reached?: boolean;
}

/** Status badge label and tone for one student row. */
export interface StudentStatus {
  label: string;
  tone: BadgeTone;
}

/** Primary action button offered directly on a student row or needs-attention item. */
export type StudentPrimaryAction = 'let-back' | 'raise' | 'reveal' | 'browser-mode' | null;

/** Whether a student needs staff attention, why, its urgency rank, and primary fix. */
export interface StudentAttention {
  needs: boolean;
  priority: number;
  reason: string;
  primaryAction: StudentPrimaryAction;
}

/** Replaces internal jargon in server-recorded flag details with plain staff copy. */
export function plainFlagDetail(detail: string): string {
  return detail
    .replace(/\bHeartbeats stopped at\b/g, 'No signal since')
    .replace(/\bheartbeats stopped at\b/g, 'no signal since')
    .replace(/\bConfig Key mismatch\b/gi, 'Safe Exam Browser settings do not match')
    .replace(/\bConfig Key\b/gi, 'Safe Exam Browser settings');
}

/** Single-word or short-phrase status and tone for one student row. */
export function studentStatus(
  row: ExamStudentRow,
  now: number,
  sebRequired: boolean,
  sebTurnedOff: boolean,
): StudentStatus {
  if (row.state === 'banned') return { label: 'Banned', tone: 'bad' };
  if (row.state === 'finished') return { label: 'Finished', tone: 'muted' };
  if (row.ended || row.state === 'ended_early') return { label: 'Ended', tone: 'bad' };
  if (sebRequired && row.seb_browser_mode) return { label: 'Browser mode', tone: 'part' };

  if (sebRequired && !sebTurnedOff) {
    const run = row.run;
    if (run && run.ended_at === null) {
      if (run.used_at === null) {
        const urgent =
          run.reconnects_used >= run.reconnect_limit ||
          run.login_wait_s > 0 ||
          now - run.made_at >= UNUSED_FOR_MS;
        return { label: 'Not signed in', tone: urgent ? 'bad' : 'wait' };
      }
      if (!run.live && run.last_seen_at !== null) {
        return { label: 'Signal lost', tone: 'bad' };
      }
      return { label: 'In the exam', tone: run.key_unverified ? 'part' : 'ok' };
    }
    if (row.state === 'in') return { label: 'In the exam', tone: 'ok' };
    return { label: 'Not started', tone: 'neutral' };
  }

  if (row.state === 'not_started') return { label: 'Not started', tone: 'neutral' };
  if (row.exempt) return { label: 'Exempt', tone: 'neutral' };
  return { label: 'In the exam', tone: 'ok' };
}

/**
 * Evaluates all needs-attention rules for one student row: ended early,
 * reconnects at 0 (even when live), signal lost, sign-in wait, never signed in
 * after 10 minutes, mismatched SEB settings, pending flags, or recent browser
 * exam exits/alerts.
 */
export function studentAttention(
  row: ExamStudentRow,
  now: number,
  sebRequired: boolean,
  sebTurnedOff: boolean,
  formatTime: (ms: number) => string,
): StudentAttention {
  if (row.ended || row.state === 'ended_early') {
    return { needs: true, priority: 0, reason: 'Attempt ended early.', primaryAction: 'let-back' };
  }

  const activeSEB = sebRequired && !sebTurnedOff && !row.seb_browser_mode && row.state !== 'finished' && row.state !== 'banned';
  const run = row.run;

  if (activeSEB && run && run.ended_at === null) {
    const stuck = stuckReason(run, now, formatTime);
    if (stuck) {
      if (stuck.raise) {
        return { needs: true, priority: 1, reason: stuck.reason, primaryAction: 'raise' };
      }
      if (run.used_at !== null && !run.live && run.last_seen_at !== null) {
        return { needs: true, priority: 2, reason: stuck.reason, primaryAction: 'browser-mode' };
      }
      if (stuck.fix === 'reveal') {
        return {
          needs: true,
          priority: 3,
          reason: stuck.reason,
          primaryAction: run.has_password ? 'reveal' : 'browser-mode',
        };
      }
      return { needs: true, priority: 5, reason: stuck.reason, primaryAction: 'browser-mode' };
    }
    if (run.reconnects_used >= run.reconnect_limit) {
      return {
        needs: true,
        priority: 1,
        reason: `0 of ${run.reconnect_limit} reconnects left.`,
        primaryAction: 'raise',
      };
    }
    if (run.key_unverified) {
      return {
        needs: true,
        priority: 6,
        reason: 'Safe Exam Browser settings do not match.',
        primaryAction: 'browser-mode',
      };
    }
  }

  if (row.pending_flags > 0) {
    return {
      needs: true,
      priority: 7,
      reason: row.pending_flags === 1 ? '1 flag waiting.' : `${row.pending_flags} flags waiting.`,
      primaryAction: null,
    };
  }

  if (row.state !== 'finished' && row.state !== 'banned') {
    if (row.last_exit_at > 0 && now - row.last_exit_at <= RECENT_EXIT_MS) {
      return { needs: true, priority: 8, reason: 'Left full screen recently.', primaryAction: null };
    }
    if (row.signs > 0) {
      return {
        needs: true,
        priority: 8,
        reason: row.signs === 1 ? '1 window alert recorded.' : `${row.signs} window alerts recorded.`,
        primaryAction: null,
      };
    }
  }

  return { needs: false, priority: 99, reason: '', primaryAction: null };
}

/** Default sort for the Students table: needs attention first, then name. */
export function compareExamStudents(
  a: ExamStudentRow,
  b: ExamStudentRow,
  now: number,
  sebRequired: boolean,
  sebTurnedOff: boolean,
  formatTime: (ms: number) => string,
): number {
  const attA = studentAttention(a, now, sebRequired, sebTurnedOff, formatTime);
  const attB = studentAttention(b, now, sebRequired, sebTurnedOff, formatTime);
  if (attA.needs !== attB.needs) return attA.needs ? -1 : 1;
  if (attA.priority !== attB.priority) return attA.priority - attB.priority;
  return a.name.localeCompare(b.name) || a.email.localeCompare(b.email) || a.user_id - b.user_id;
}

/** Counts students currently sitting the exam. */
export function inExamCount(rows: readonly ExamStudentRow[], sebRequired: boolean, sebTurnedOff: boolean): number {
  let n = 0;
  for (const r of rows) {
    if (r.state === 'finished' || r.state === 'banned' || r.ended || r.state === 'ended_early') continue;
    if (r.state === 'in') {
      n++;
      continue;
    }
    if (sebRequired && !sebTurnedOff && r.run && r.run.used_at !== null && r.run.ended_at === null) {
      n++;
    }
  }
  return n;
}

/** Top state line for the staff exam page. */
export function examStateLine(inExam: number, needHelp: number, flagsWaiting: number): string {
  const help = needHelp === 1 ? '1 needs help' : `${needHelp} need help`;
  const flags = flagsWaiting === 1 ? '1 flag waiting' : `${flagsWaiting} flags waiting`;
  return `${inExam} in the exam, ${help}, ${flags}`;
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
