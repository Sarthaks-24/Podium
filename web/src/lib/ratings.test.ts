import { describe, expect, it } from 'vitest';
import { clockText, mergePlayers, searchRows, type BattlePlayer, type PointsPlayer } from './ratings';

const b = (id: number, name: string, battle_name: string, last_battle = 0): BattlePlayer => ({
  user_id: id, name, email: `${name.toLowerCase().replace(' ', '.')}@college.edu`, battle_name, rating: 1200, battles: 0, streak: 0, best_streak: 0, last_battle, blocked: false,
});
const p = (id: number, total: number, last_activity: number): PointsPlayer => ({ user_id: id, name: '', email: '', total, contests: 1, hidden: false, last_activity });

describe('ratings rows', () => {
  const battles = [b(1, 'Asha Rao', 'Fox', 100), b(2, 'Kabir Rao', 'Owl', 900)];

  it('joins on user id and takes the later activity', () => {
    const rows = mergePlayers(battles, [p(1, 50, 500)]);
    expect(rows[0].points?.total).toBe(50);
    expect(rows[0].last_activity).toBe(500);
    expect(rows[1].points).toBeNull();
    expect(rows[1].last_activity).toBe(900);
  });

  it('keeps every student when points are off', () => {
    expect(mergePlayers(battles, null)).toHaveLength(2);
  });

  it('searches real name, email and battle name', () => {
    const rows = mergePlayers(battles, null);
    expect(searchRows(rows, 'asha')).toHaveLength(1);
    expect(searchRows(rows, 'KABIR.RAO@')).toHaveLength(1);
    expect(searchRows(rows, 'owl')[0].user_id).toBe(2);
    expect(searchRows(rows, '  ')).toHaveLength(2);
    expect(searchRows(rows, 'nobody')).toHaveLength(0);
  });

  it('writes seconds as minutes and seconds', () => {
    expect(clockText(125)).toBe('2:05');
    expect(clockText(-1)).toBe('0:00');
  });
});
