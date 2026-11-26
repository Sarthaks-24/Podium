/**
 * What the Ratings tab of the Dashboard reads: the battle and points player
 * lists (docs/API.md "Battles: admin" and "Contest points"), merged by user
 * id into one row per student, and the search over them. The server decides
 * who may do what; this only shapes the rows.
 */

/** One row of GET /api/admin/battles/players. */
export interface BattlePlayer {
  user_id: number;
  name: string;
  email: string;
  battle_name: string;
  rating: number;
  battles: number;
  streak: number;
  best_streak: number;
  last_battle: number;
  blocked: boolean;
}

/** One row of GET /api/admin/points/players. */
export interface PointsPlayer {
  user_id: number;
  name: string;
  email: string;
  total: number;
  contests: number;
  hidden: boolean;
  last_activity: number;
}

/** One student, with the battle fields and, when points are on, the points fields. */
export interface RatingRow extends BattlePlayer {
  points: PointsPlayer | null;
  /** The later of the last battle and the last points award or adjustment, 0 when neither. */
  last_activity: number;
}

/** Joins the two lists on user id; the battles list names every student. */
export function mergePlayers(battles: readonly BattlePlayer[], points: readonly PointsPlayer[] | null): RatingRow[] {
  const byId = new Map((points ?? []).map((p) => [p.user_id, p]));
  return battles.map((b) => {
    const p = byId.get(b.user_id) ?? null;
    return { ...b, points: p, last_activity: Math.max(b.last_battle, p?.last_activity ?? 0) };
  });
}

/** Rows whose real name, email or battle name contains the text, ignoring case. */
export function searchRows(rows: readonly RatingRow[], text: string): RatingRow[] {
  const q = text.trim().toLowerCase();
  if (q === '') return [...rows];
  return rows.filter((r) => [r.name, r.email, r.battle_name].some((v) => v.toLowerCase().includes(q)));
}

/** One row of GET /api/admin/battles. */
export interface BattleRow {
  id: number;
  code: string;
  state: string;
  host: string;
  host_battle_name: string;
  players: number;
  minutes: number;
  created_at: number;
  started_at: number | null;
  ended_at: number | null;
  ended_by?: string;
  finalised: boolean;
  rated: boolean;
  unrated_reason?: string;
}

export interface BattleResultPlayer {
  name: string;
  battle_name?: string;
  user_id?: number;
  place: number;
  solved: number;
  seconds: number;
  wrong: number;
  left: boolean;
  gave_up: boolean;
  judge_error: boolean;
  before?: number;
  after?: number;
  change?: number;
}

export interface BattleResults {
  id: number;
  code: string;
  minutes: number;
  problem_count: number;
  started_at: number | null;
  ended_at: number | null;
  ended_by: string;
  finalised: boolean;
  rated: boolean;
  unrated_reason?: string;
  players: BattleResultPlayer[];
}

const ENDED_BY: Record<string, string> = { timer: 'the timer', all_finished: 'everyone finishing', host: 'the host', admin: 'an admin' };
const UNRATED: Record<string, string> = {
  host_chose: 'the host chose an unrated battle',
  admin_ended: 'an admin ended it',
  host_ended: 'the host ended it early',
  too_few_solvers: 'fewer than two players solved anything',
};

export const endedByText = (by: string | undefined) => (by ? (ENDED_BY[by] ?? by) : '');
export const unratedText = (reason: string | undefined) => (reason ? (UNRATED[reason] ?? reason) : '');

/** Whole seconds as m:ss. */
export function clockText(seconds: number): string {
  const s = Math.max(0, Math.round(seconds));
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`;
}
