/**
 * Contest pins and the site audit feed as the web app sees them: the pin
 * fields on AdminContest, the answer of "Update students now" (PUT
 * .../problems/{label}/revision), and SiteAuditEntry from
 * GET /api/admin/site-audit (the Dashboard's Audit tab). The contest "Changes" feed
 * reuses AuditEntry from lib/contests.ts. No route here ever carries a
 * test's input or output.
 */
import { countOf, isRole, roleLabel } from './format';

// Pins (organisers).

/** The pin fields AdminContest.problems[] gains. */
export interface ProblemPin {
  label: string;
  problem_id: number;
  revision_id?: number;
  rev?: number;
  latest_revision_id?: number;
  latest_rev?: number;
  /** The newest revision differs from the pinned one and is validated. */
  update_available?: boolean;
  /** The newest revision differs only in its title or statement: no rejudge needed. */
  update_statement_only?: boolean;
  reconstructed?: boolean;
}

/** PUT /api/admin/contests/{id}/problems/{label}/revision. */
export interface PinUpdate<C = unknown> {
  contest: C;
  /** A prefilled announcement for the console to offer; never posted by the server. */
  announcement_md: string;
  statement_changed: boolean;
  rejudge_needed: boolean;
  server_now?: number;
}

/** The path of "Update students now". */
export function pinPath(contestId: number | string, label: string): string {
  return `/api/admin/contests/${encodeURIComponent(String(contestId))}/problems/${encodeURIComponent(label)}/revision`;
}

/**
 * What the update does, said before the organiser confirms it, in the
 * words of design/words.md ("Update students now", never "revision").
 */
export function updateEffect(p: Pick<ProblemPin, 'label' | 'update_statement_only'>): string {
  const lead = `Students get the edited problem ${p.label} the next time they open it.`;
  return p.update_statement_only
    ? `${lead} Only the statement changed, so no submission is judged again.`
    : `${lead} The tests or limits changed too: judge the problem again afterwards so every score uses the new tests.`;
}

/** One problem whose points an update on an ended contest would change. */
export interface EndedProblem {
  label: string;
  from: number[];
  to: number[];
}

/** What a 409 ended_scores_change says: the problems and how many students' totals move. */
export interface EndedChange {
  problems: EndedProblem[];
  students: number;
}

function pointList(v: unknown): number[] {
  return Array.isArray(v) ? v.filter((n): n is number => typeof n === 'number') : [];
}

/** The detail of an ended_scores_change error (its `existing` field), or null when it is not one. */
export function endedChange(code: string, existing: unknown): EndedChange | null {
  if (code !== 'ended_scores_change' || typeof existing !== 'object' || existing === null) return null;
  const { problems, students } = existing as { problems?: unknown; students?: unknown };
  const list = Array.isArray(problems) ? problems : [];
  return {
    problems: list.flatMap((p) => {
      if (typeof p !== 'object' || p === null) return [];
      const { label, from, to } = p as Record<string, unknown>;
      return typeof label === 'string' ? [{ label, from: pointList(from), to: pointList(to) }] : [];
    }),
    students: typeof students === 'number' ? students : 0,
  };
}

/** The list the second confirmation shows: each problem's points (the message already counts the students). */
export function endedItems(c: EndedChange): string[] {
  const sum = (n: number[]) => n.reduce((a, b) => a + b, 0);
  return c.problems.map((p) => `Problem ${p.label}: points per part ${p.from.join(', ')} become ${p.to.join(', ')} (total ${sum(p.from)} to ${sum(p.to)}).`);
}

/** True when any part of any problem gets more points: scores rise only after Judge again, lowering applies at once. */
export function endedRaisesPoints(c: EndedChange): boolean {
  return c.problems.some((p) => p.to.some((n, i) => n > (p.from[i] ?? 0)));
}

export interface SiteAuditEntry {
  id: number;
  at: number;
  action: string;
  /** null for changes the server made itself, such as a change of run mode. */
  actor: { user_id: number; email: string; role: string } | null;
  subject_email: string;
  details: Record<string, unknown>;
}

/** GET /api/admin/site-audit. */
export interface SiteAuditPage {
  entries: SiteAuditEntry[];
  page: number;
  has_more: boolean;
  server_now?: number;
}

/** The actions the History filter offers, with their words. Unknown ones still show by name. */
export const SITE_ACTIONS: readonly { id: string; label: string }[] = [
  { id: 'role_granted', label: 'Role given' },
  { id: 'role_revoked', label: 'Role removed' },
  { id: 'person_added', label: 'Added to the list' },
  { id: 'list_imported', label: 'List pasted' },
  { id: 'person_removed', label: 'Removed from the list' },
  { id: 'let_in', label: 'Let in' },
  { id: 'signin_closed', label: 'Sign-in closed' },
  { id: 'signin_opened', label: 'Sign-in opened' },
  { id: 'account_disabled', label: 'Account disabled' },
  { id: 'account_enabled', label: 'Account enabled' },
  { id: 'sessions_ended', label: 'Sessions ended' },
  { id: 'google_reset', label: 'Google link reset' },
  { id: 'mode_changed', label: 'Run mode changed' },
  { id: 'settings_changed', label: 'Organisation changed' },
  { id: 'keep_signed_in_changed', label: 'Staying signed in changed' },
  { id: 'user_forgotten', label: 'Account erased' },
  { id: 'personal_data_exported', label: 'Personal data exported' },
  { id: 'problem_deleted', label: 'Problem deleted' },
  { id: 'prompt_saved', label: 'AI prompt saved' },
  { id: 'prompt_restored', label: 'AI prompt restored' },
  { id: 'prompt_reset', label: 'AI prompt reset' },
  { id: 'battles_settings_changed', label: 'Battle settings changed' },
  { id: 'battle_blocked', label: 'Blocked from battles' },
  { id: 'battle_unblocked', label: 'Unblocked from battles' },
  { id: 'battle_name_reset', label: 'Battle name reset' },
  { id: 'battle_rating_edited', label: 'Battle rating edited' },
  { id: 'battle_leaderboard', label: 'Battle leaderboard shown or hidden' },
  { id: 'points_adjusted', label: 'Contest points adjusted' },
  { id: 'points_switched', label: 'Contest points switched' },
  { id: 'points_leaderboard', label: 'Points leaderboard shown or hidden' },
  { id: 'ban_made', label: 'Ban made' },
  { id: 'ban_lifted', label: 'Ban lifted' },
  { id: 'problem_accepted', label: 'Problem accepted without review' },
  { id: 'problem_acceptance_withdrawn', label: 'Acceptance withdrawn' },
  { id: 'problem_tags_removed', label: 'Tags removed' },
];

const PROMPT_KINDS: Record<string, string> = { wizard_rules: 'wizard rules', pack_rules: 'outside-AI rules', preferences: 'preferences' };

/** The organisation's fields as the Organisation tab names them. */
const ORG_FIELDS: Record<string, string> = {
  name: 'name',
  contact_email: 'contact email',
  phone: 'phone',
  privacy_contact: 'privacy contact',
  export_roles: 'who can export personal data',
};

/** "name", "name and phone", "name, phone and contact email". */
function listWords(words: string[]): string {
  return words.length < 2 ? (words[0] ?? '') : `${words.slice(0, -1).join(', ')} and ${words[words.length - 1]}`;
}

function roleWord(v: unknown): string {
  return isRole(v) ? roleLabel(v).toLowerCase() : String(v ?? '');
}

function ended(n: unknown): string {
  return typeof n === 'number' && n > 0 ? `; ${countOf(n, 'session')} ended` : '';
}

/** One sentence for a site audit row, in the past tense. */
export function siteAuditSummary(e: Pick<SiteAuditEntry, 'action' | 'subject_email' | 'details'>): string {
  const d = e.details ?? {};
  const who = e.subject_email || 'someone';
  const str = (k: string) => (typeof d[k] === 'string' ? (d[k] as string) : '');
  switch (e.action) {
    case 'role_granted':
      // The server writes from_role "none" for someone who had no account yet.
      return d.from_role && d.from_role !== 'student' && d.from_role !== 'none'
        ? `Changed ${who} from ${roleWord(d.from_role)} to ${roleWord(d.role)}`
        : `Made ${who} an ${roleWord(d.role)}`;
    case 'role_revoked':
      return `Removed ${who} as ${roleWord(d.from_role)}${ended(d.sessions_ended)}`;
    case 'person_added':
      return `Added ${who} to the list`;
    case 'list_imported':
      return `Added ${countOf(typeof d.added === 'number' ? d.added : 0, 'person', 'people')} to the list`;
    case 'person_removed':
      return d.deleted === true ? `Removed ${who} from the list` : `Removed ${who} from the list and disabled the account${ended(d.sessions_ended)}`;
    case 'signin_closed':
      return 'Closed sign-in for everyone below admin';
    case 'signin_opened':
      return 'Opened sign-in';
    case 'let_in':
      return `Let ${who} in after a refused sign-in`;
    // Rows from before v4 (V4-15).
    case 'domain_added':
      return `Allowed @${str('domain')} to sign in`;
    case 'domain_removed':
      return `Removed @${str('domain')} from the allowed list${ended(d.sessions_ended)}`;
    case 'account_disabled':
      return `Disabled ${who}${ended(d.sessions_ended)}`;
    case 'account_enabled':
      return `Enabled ${who}`;
    case 'sessions_ended':
      return `Ended ${countOf(typeof d.count === 'number' ? d.count : 0, 'session')} of ${who}`;
    case 'google_reset':
      return `Reset the Google account link of ${who}${ended(d.sessions_ended)}`;
    case 'mode_changed':
      return `The server started in ${str('to') || 'another'} mode${str('from') ? ` (was ${str('from')})` : ''}${ended(d.sessions_ended)}`;
    case 'settings_changed': {
      const fields = Array.isArray(d.fields) ? (d.fields as unknown[]).map((f) => ORG_FIELDS[String(f)] ?? String(f)) : [];
      return fields.length > 0 ? `Changed the organisation's ${listWords(fields)}` : "Changed the organisation's details";
    }
    case 'keep_signed_in_changed':
      return `Changed who stays signed in${ended(d.sessions_ended)}`;
    case 'problem_deleted':
      return `Deleted problem ${str('slug') || (typeof d.problem_id === 'number' ? d.problem_id : '')}`.trim();
    case 'prompt_saved':
    case 'prompt_restored':
    case 'prompt_reset': {
      const verb = e.action === 'prompt_saved' ? 'Saved' : e.action === 'prompt_restored' ? 'Restored' : 'Reset';
      const kind = PROMPT_KINDS[str('kind')] ?? 'AI prompt';
      return `${verb} the ${kind}${typeof d.version_id === 'number' ? ` (version ${d.version_id})` : ''}`;
    }
    case 'user_forgotten':
      return `Erased account ${typeof d.user_id === 'number' ? d.user_id : ''} at the person's request`.replace('  ', ' ');
    case 'personal_data_exported': {
      const fmt = str('format') === 'zip' ? 'zip' : 'JSON';
      return `Exported personal data for ${who} (${fmt})`;
    }
    case 'ban_made':
      return `Banned ${who} (${str('scope') || 'site'})${ended(d.sessions_ended)}`;
    case 'ban_lifted':
      return `Lifted the ${str('scope') || 'site'} ban of ${who}`;
    case 'problem_accepted':
      return `Accepted problem ${str('slug') || (typeof d.problem_id === 'number' ? d.problem_id : '')} without review`.replace('  ', ' ');
    case 'problem_acceptance_withdrawn':
      return `Withdrew acceptance of problem ${str('slug') || (typeof d.problem_id === 'number' ? d.problem_id : '')}`.trim();
    case 'problem_tags_removed':
      return `Removed tag "${str('tag')}" from ${countOf(typeof d.count === 'number' ? d.count : 0, 'problem')}`;
  }
  return e.action;
}

/** Who made a site audit change: "priya@college.edu (Owner)", or "The server". */
export function actorText(actor: SiteAuditEntry['actor']): string {
  if (!actor) return 'The server';
  return isRole(actor.role) ? `${actor.email} (${roleLabel(actor.role)})` : actor.email;
}

/** The query string of a History or Changes request; empty filters are left out. */
export function feedQuery(params: Record<string, string | number | undefined>): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v !== undefined && v !== '') q.set(k, String(v));
  }
  const s = q.toString();
  return s === '' ? '' : `?${s}`;
}
