/**
 * What the battles screens (v2.2.0, stage J2) send and read: the shapes of
 * docs/API.md "Battles: rooms" and "Battles: problem flag and pool", the
 * calls to those routes, and the small pure rules the setup form uses
 * (how many problems match, the room code alphabet, the invite link).
 *
 * The rating and leaderboard shapes (BattleMe, BattleLeaderboard) are the
 * web's own reading of PLAN section 3.9 for the routes of stage G, which the
 * server does not have yet. Both calls treat a 404 as "not available" and the
 * screen then hides that area.
 *
 * Every module under routes/battles/ is in a lazy chunk; scripts/size-budget.mjs
 * fails the build when this file's route strings reach the first load.
 */
import { ApiError, getJSON, sendJSON } from '../../lib/api';

export type Difficulty = 'easy' | 'medium' | 'hard' | 'mixed';

export const DIFFICULTIES: readonly { id: Difficulty; label: string }[] = [
  { id: 'easy', label: 'Easy' },
  { id: 'medium', label: 'Medium' },
  { id: 'hard', label: 'Hard' },
  { id: 'mixed', label: 'Mixed' },
];

export const MINUTES_MIN = 10;
export const MINUTES_MAX = 90;
export const PROBLEMS_MAX = 5;

/** The characters of a room code: no I, L, O, 0 or 1 (server: battles room codes). */
export const CODE_ALPHABET = 'ABCDEFGHJKMNPQRSTUVWXYZ23456789';
export const CODE_LENGTH = 4;

/** One topic of GET /api/battles/pool; `total` counts problems under it. */
export interface PoolTopic {
  id: string;
  name: string;
  easy: number;
  medium: number;
  hard: number;
  unset: number;
  total: number;
}

export interface Pool {
  eligible: number;
  topics: PoolTopic[];
}

/** The settings a host chooses; the body of Create and of the host's change. */
export interface RoomSettings {
  topics: string[];
  difficulty: Difficulty;
  problems: number;
  minutes: number;
  rated: boolean;
}

export interface RoomPlayer {
  name: string;
  battle_name?: string;
  host: boolean;
  me: boolean;
  left: boolean;
  gave_up: boolean;
  finished: boolean;
  solved: number;
}

export type RoomState = 'waiting' | 'running' | 'ended' | 'closed';

/** A room as the server answers it. Times are Unix milliseconds. */
export interface Room {
  id: number;
  code: string;
  state: RoomState;
  topics: string[];
  difficulty: Difficulty;
  problem_count: number;
  minutes: number;
  rated: boolean;
  created_at: number;
  started_at: number | null;
  ends_at: number | null;
  ended_at: number | null;
  ended_by?: string;
  players_max: number;
  players: RoomPlayer[];
  problems: { position: number; title: string }[];
  you: { host: boolean; player: boolean; left: boolean; gave_up: boolean };
  server_now: number;
  note?: string;
}

/** One player's standing on one problem in a `battle_room` event's table (docs/API.md). */
export interface LiveProblem {
  position: number;
  solved: boolean;
  /** Milliseconds from the start to the solving Submit. */
  solve_ms?: number;
  wrong: number;
  pending: boolean;
}

/** One player of a `battle_room` event's table. */
export interface LiveRow {
  name: string;
  left: boolean;
  gave_up: boolean;
  problems: LiveProblem[];
}

/** One player of GET /api/battles/battles/{id}. */
export interface ResultPlayer {
  name: string;
  me: boolean;
  place: number;
  solved: number;
  /** Total seconds, penalties included. */
  seconds: number;
  wrong: number;
  penalty_seconds: number;
  solves: { position: number; seconds: number }[];
  judge_error: boolean;
  left: boolean;
  gave_up: boolean;
  before?: number;
  after?: number;
  change?: number;
}

export type UnratedReason = 'host_chose' | 'admin_ended' | 'host_ended' | 'too_few_solvers';

/** GET /api/battles/battles/{id}, the results of an ended room. */
export interface Results {
  id: number;
  code: string;
  minutes: number;
  problem_count: number;
  started_at: number;
  ended_at: number;
  ended_by: string;
  finalised: boolean;
  rated: boolean;
  unrated_reason?: UnratedReason;
  players: ResultPlayer[];
}

/** GET /api/battles/me (stage G, shape assumed from PLAN 3.9 and DESIGN 5.4). */
export interface BattleMe {
  rating: number;
  /** The change of the last rated battle, or null before the first one. */
  last_change: number | null;
  streak: number;
  battles: number;
  /** Staff rating edits, newest first: the amount and "Adjusted by staff". */
  adjustments?: { delta: number; at: number; note: string }[];
}

/** One line of GET /api/battles/leaderboard (stage G, shape assumed). */
export interface LeaderboardRow {
  place: number;
  name: string;
  rating: number;
  battles: number;
  me?: boolean;
}

export interface BattleLeaderboard {
  rows: LeaderboardRow[];
}

/** True for the server's refusal of a blocked student. */
export function isBlocked(e: unknown): boolean {
  return e instanceof ApiError && e.code === 'battle_blocked';
}

/** True for a 404, which the student routes answer while battles are off. */
export function isMissing(e: unknown): boolean {
  return e instanceof ApiError && e.status === 404;
}

/** Upper-cases a typed code and drops anything that is not in the alphabet, cut to 4 characters. */
export function normaliseCode(input: string): string {
  return [...input.toUpperCase()].filter((c) => CODE_ALPHABET.includes(c)).slice(0, CODE_LENGTH).join('');
}

export function validCode(code: string): boolean {
  return code.length === CODE_LENGTH && [...code].every((c) => CODE_ALPHABET.includes(c));
}

/** The invite link of a room; opening it joins the room. */
export function inviteLink(origin: string, code: string): string {
  return `${origin}/battles/join/${encodeURIComponent(code)}`;
}

/** Where a room's players belong for its state: the waiting room, or the battle screen. */
export function roomPath(room: Pick<Room, 'code' | 'state'>): string {
  return room.state === 'running' ? `/battles/play/${encodeURIComponent(room.code)}` : `/battles/room/${encodeURIComponent(room.code)}`;
}

/** Players still in the room. */
export function present(room: Pick<Room, 'players'>): RoomPlayer[] {
  return room.players.filter((p) => !p.left);
}

/**
 * How many eligible problems match the topics and difficulty. A problem with
 * several topics counts under each, so with two or more topics the sum is an
 * upper bound (capped at the pool's distinct total) and `exact` is false.
 * No topic chosen counts every topic.
 */
export function matching(pool: Pool, topics: readonly string[], difficulty: Difficulty): { count: number; exact: boolean } {
  const chosen = topics.length > 0 ? pool.topics.filter((t) => topics.includes(t.id)) : pool.topics;
  const per = (t: PoolTopic) => (difficulty === 'mixed' ? t.total : t[difficulty]);
  const sum = chosen.reduce((n, t) => n + per(t), 0);
  if (chosen.length <= 1) return { count: sum, exact: true };
  return { count: Math.min(sum, pool.eligible), exact: false };
}

/** The most problems a room may ask for with this many matches. */
export function problemCap(count: number): number {
  return Math.max(0, Math.min(PROBLEMS_MAX, count));
}

/** The one-line description of a room's settings, as the waiting room shows it. */
export function settingsLine(room: Pick<Room, 'topics' | 'difficulty' | 'problem_count' | 'minutes' | 'rated'>, names: ReadonlyMap<string, string>): string {
  const topics = room.topics.map((t) => names.get(t) ?? t).join(', ');
  const difficulty = DIFFICULTIES.find((d) => d.id === room.difficulty)?.label ?? room.difficulty;
  const problems = room.problem_count === 1 ? '1 problem' : `${room.problem_count} problems`;
  return `${topics}. ${difficulty}, ${problems}, ${room.minutes} minutes, ${room.rated ? 'rated' : 'unrated'}.`;
}

/** The sentence under the setup form's fields about what the settings match. */
export function matchSentence(match: { count: number; exact: boolean }, topicCount: number): string {
  if (topicCount === 0) return 'Choose at least one topic.';
  if (match.count === 0) return 'No problem matches. Change the topics or the difficulty.';
  const n = match.count === 1 ? '1 problem' : `${match.count} problems`;
  const lead = match.exact ? `${n} ${match.count === 1 ? 'matches' : 'match'}` : `Up to ${n} may match`;
  return `${lead}. Problems you already solved in a battle are picked last.`;
}

// The route strings are written out whole: scripts/size-budget.mjs looks for them in the first load.
const room = (code: string) => `/api/battles/rooms/${encodeURIComponent(code)}`;

export const getPool = () => getJSON<Pool>('/api/battles/pool');
export const getBattleName = () => getJSON<{ name: string }>('/api/battles/me/name');
export const putBattleName = (name: string) => sendJSON<{ name: string }>('PUT', '/api/battles/me/name', { name });
export const getRoom = (code: string) => getJSON<Room>(room(code));
export const createRoom = (s: RoomSettings) => sendJSON<Room>('POST', '/api/battles/rooms', s);
export const changeRoom = (code: string, s: RoomSettings) => sendJSON<Room>('PUT', room(code), s);
export const joinRoom = (code: string) => sendJSON<Room>('POST', `${room(code)}/join`);
export const leaveRoom = (code: string) => sendJSON<Room>('POST', `${room(code)}/leave`);
export const startRoom = (code: string) => sendJSON<Room>('POST', `${room(code)}/start`);
export const giveUp = (code: string) => sendJSON<Room>('POST', `${room(code)}/give-up`);
export const endBattle = (code: string) => sendJSON<Room>('POST', `${room(code)}/end`);
export const getResults = (id: number) => getJSON<Results>(`/api/battles/battles/${id}`);
export const getMyBattles = () => getJSON<BattleMe>('/api/battles/me');
export const getLeaderboard = () => getJSON<BattleLeaderboard>('/api/battles/leaderboard');
export const setLeaderboardsHidden = (hidden: boolean) => sendJSON<{ hidden: boolean }>('PUT', '/api/me/leaderboards', { hidden });

/** True when battles are off: the pool route, which any student may read, answers 404. */
export async function battlesAreOff(): Promise<boolean> {
  try {
    await getPool();
    return false;
  } catch (e) {
    return isMissing(e);
  }
}
