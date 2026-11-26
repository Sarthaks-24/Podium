/**
 * The pure rules of the battle screen and its results (v2.2.0, stage J3):
 * how the live table is put in order and read, how times are written, and
 * the sentence for a battle that does not count for ratings. The screens
 * (BattlePlay, ScoreTable, BattleResults) only draw what this returns.
 */
import type { LiveProblem, LiveRow, Room, UnratedReason } from './api';

/** Time added for each wrong Submit on a problem the player later solved (docs/ARCHITECTURE.md). */
export const PENALTY_MS = 5 * 60_000;

export interface Standing {
  place: number;
  row: LiveRow;
  me: boolean;
  solved: number;
  /** Solve times plus penalties, in ms. */
  totalMs: number;
  cells: LiveProblem[];
}

/** The cell of one problem; a player with no Submit yet has an empty one. */
function cell(row: LiveRow, position: number): LiveProblem {
  return row.problems.find((p) => p.position === position) ?? { position, solved: false, wrong: 0, pending: false };
}

/**
 * The table by place: most solved first, then the lower total time, equal
 * both sharing a place (the server's rule, PLAN 3.6).
 */
export function standings(table: readonly LiveRow[], positions: readonly number[], myName: string): Standing[] {
  const rows = table.map((row) => {
    const cells = positions.map((p) => cell(row, p));
    const solved = cells.filter((c) => c.solved).length;
    const totalMs = cells.filter((c) => c.solved).reduce((n, c) => n + (c.solve_ms ?? 0) + c.wrong * PENALTY_MS, 0);
    return { row, me: row.name === myName, solved, totalMs, cells };
  });
  rows.sort((a, b) => b.solved - a.solved || a.totalMs - b.totalMs || a.row.name.localeCompare(b.row.name));
  const out: Standing[] = [];
  rows.forEach((r, i) => {
    const before = out[i - 1];
    const same = before !== undefined && before.solved === r.solved && before.totalMs === r.totalMs;
    out.push({ ...r, place: same ? before.place : i + 1 });
  });
  return out;
}

/** The rows to show before a table event has come: one per player in the room, nothing solved yet. */
export function fallbackTable(room: Pick<Room, 'players'>): LiveRow[] {
  return room.players.filter((p) => !p.left).map((p) => ({ name: p.name, left: p.left, gave_up: p.gave_up, problems: [] }));
}

/** m:ss up to an hour, h:mm:ss beyond. */
export function clockText(ms: number): string {
  const total = Math.max(0, Math.floor(ms / 1000));
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  const two = (n: number) => String(n).padStart(2, '0');
  return h > 0 ? `${h}:${two(m)}:${two(s)}` : `${m}:${two(s)}`;
}

/** One problem's cell in words, for the screen reader. */
export function cellText(c: LiveProblem): string {
  if (c.solved) return c.wrong > 0 ? `Solved at ${clockText(c.solve_ms ?? 0)}, ${c.wrong} wrong before` : `Solved at ${clockText(c.solve_ms ?? 0)}`;
  if (c.pending) return c.wrong > 0 ? `Judging, ${c.wrong} wrong before` : 'Judging';
  if (c.wrong > 0) return `${c.wrong} wrong`;
  return 'Not tried';
}

/** The visible short form of a cell: the time, "...", "-2", or a dash. */
export function cellShort(c: LiveProblem): string {
  if (c.solved) return clockText(c.solve_ms ?? 0);
  if (c.pending) return c.wrong > 0 ? `... -${c.wrong}` : '...';
  return c.wrong > 0 ? `-${c.wrong}` : '-';
}

/** The summary line above the table, which a screen reader hears when it changes. */
export function summaryLine(list: readonly Standing[], total: number): string {
  const me = list.find((s) => s.me);
  if (!me) return list.length === 1 ? '1 player.' : `${list.length} players.`;
  const of = list.length === 1 ? 'alone' : `of ${list.length}`;
  const solved = me.solved === 1 ? '1 problem' : `${me.solved} problems`;
  return `You are in place ${me.place} ${of}, with ${solved} of ${total} solved.`;
}

const UNRATED: Record<UnratedReason, string> = {
  host_chose: 'The host chose an unrated battle.',
  admin_ended: 'An admin ended the battle.',
  host_ended: 'The host ended the battle early.',
  too_few_solvers: 'Fewer than two players solved a problem.',
};

/** Why a battle did not count for ratings, in plain words. */
export function unratedText(reason: string | undefined): string {
  return UNRATED[reason as UnratedReason] ?? 'This battle did not count for ratings.';
}

/** A signed rating change: +16, -12, or 0. */
export function changeText(n: number): string {
  return n > 0 ? `+${n}` : n < 0 ? `-${Math.abs(n)}` : '0';
}
