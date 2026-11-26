/**
 * What the contest points page (v2.2.0, stage J3) reads: the shapes of
 * docs/API.md "Contest points" and the two calls. A 404 from either means
 * points are off (me) or the leaderboard is hidden (leaderboard).
 *
 * Every module under routes/points/ is in a lazy chunk; scripts/size-budget.mjs
 * fails the build when this file's route strings reach the first load.
 */
import { ApiError, getJSON } from '../../lib/api';

export interface Award {
  contest_id: number;
  title: string;
  place: number;
  field: number;
  points: number;
  at: number;
  removed: boolean;
  note?: string;
}

export interface Adjustment {
  delta: number;
  at: number;
  note: string;
}

export interface PointsMe {
  total: number;
  contests: number;
  awards: Award[];
  adjustments: Adjustment[];
}

export interface PointsRow {
  place: number;
  name: string;
  points: number;
  contests: number;
  /** True on the viewer's own row. */
  me?: boolean;
}

export interface PointsBoard {
  shown: boolean;
  rows: PointsRow[];
  /** The viewer's own line; `place` is 0 when they are hidden from the public list. */
  me: { place: number; points: number; contests: number };
}

export const getPointsMe = () => getJSON<PointsMe>('/api/points/me');
export const getPointsBoard = () => getJSON<PointsBoard>('/api/points/leaderboard');

/** True for the 404 a switched-off feature or a hidden leaderboard answers. */
export function isMissing(e: unknown): boolean {
  return e instanceof ApiError && e.status === 404;
}

/** The total as shown: never below 0. */
export const shownTotal = (n: number): number => Math.max(0, n);

/** A signed amount for an adjustment: +25 or -10. */
export const signed = (n: number): string => (n > 0 ? `+${n}` : String(n));

export interface HistoryLine {
  key: string;
  at: number;
  kind: 'award' | 'removed' | 'adjusted';
  title: string;
  detail: string;
  amount: number;
}

/** Awards and adjustments as one list, newest first. */
export function history(me: PointsMe): HistoryLine[] {
  const lines: HistoryLine[] = [
    ...me.awards.map((a): HistoryLine => ({
      key: `a${a.contest_id}`,
      at: a.at,
      kind: a.removed ? 'removed' : 'award',
      title: a.title,
      detail: a.removed ? (a.note ?? 'Removed after integrity review') : `Best result: place ${a.place} of ${a.field}`,
      amount: a.points,
    })),
    ...me.adjustments.map((j, i): HistoryLine => ({ key: `j${i}`, at: j.at, kind: 'adjusted', title: 'Adjusted by staff', detail: '', amount: j.delta })),
  ];
  return lines.sort((x, y) => y.at - x.at);
}
