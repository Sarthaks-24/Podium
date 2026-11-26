import { describe, expect, it } from 'vitest';
import { ApiError } from '../../lib/api';
import { inviteLink, isBlocked, matchSentence, matching, normaliseCode, problemCap, roomPath, settingsLine, validCode, type Pool, type Room } from './api';
import { watchRoom } from './live';

const pool: Pool = {
  eligible: 5,
  topics: [
    { id: 'arrays', name: 'Arrays', easy: 2, medium: 1, hard: 0, unset: 0, total: 3 },
    { id: 'math', name: 'Math', easy: 1, medium: 2, hard: 0, unset: 1, total: 4 },
    { id: 'trees', name: 'Trees', easy: 0, medium: 0, hard: 0, unset: 0, total: 0 },
  ],
};

describe('room codes', () => {
  it('upper-cases, drops letters the alphabet lacks and cuts to 4', () => {
    expect(normaliseCode(' k7q2 ')).toBe('K7Q2');
    expect(normaliseCode('a-i0l1b')).toBe('AB');
    expect(normaliseCode('abcdefg')).toBe('ABCD');
  });
  it('accepts only a full code', () => {
    expect(validCode('K7Q2')).toBe(true);
    expect(validCode('K7Q')).toBe(false);
    expect(validCode('K7Q0')).toBe(false);
  });
  it('builds the invite link and the room path', () => {
    expect(inviteLink('https://podium.example', 'K7Q2')).toBe('https://podium.example/battles/join/K7Q2');
    expect(roomPath({ code: 'K7Q2', state: 'waiting' })).toBe('/battles/room/K7Q2');
    expect(roomPath({ code: 'K7Q2', state: 'running' })).toBe('/battles/play/K7Q2');
  });
});

describe('matching problems', () => {
  it('is exact for one topic', () => {
    expect(matching(pool, ['arrays'], 'easy')).toEqual({ count: 2, exact: true });
    expect(matching(pool, ['math'], 'mixed')).toEqual({ count: 4, exact: true });
  });
  it('is an upper bound capped at the pool for several topics', () => {
    expect(matching(pool, ['arrays', 'math'], 'mixed')).toEqual({ count: 5, exact: false });
    expect(matching(pool, ['arrays', 'math'], 'easy')).toEqual({ count: 3, exact: false });
  });
  it('counts every topic when none is chosen', () => {
    expect(matching(pool, [], 'medium')).toEqual({ count: 3, exact: false });
  });
  it('caps the problem count at 5 and at the matches', () => {
    expect(problemCap(12)).toBe(5);
    expect(problemCap(2)).toBe(2);
    expect(problemCap(0)).toBe(0);
  });
  it('says what matches', () => {
    expect(matchSentence({ count: 4, exact: true }, 1)).toBe('4 problems match. Problems you already solved in a battle are picked last.');
    expect(matchSentence({ count: 1, exact: true }, 1)).toContain('1 problem matches.');
    expect(matchSentence({ count: 3, exact: false }, 2)).toContain('Up to 3 problems may match');
    expect(matchSentence({ count: 0, exact: true }, 1)).toContain('No problem matches');
    expect(matchSentence({ count: 0, exact: true }, 0)).toBe('Choose at least one topic.');
  });
});

describe('the settings line', () => {
  it('names topics, difficulty, problems, minutes and rating', () => {
    const names = new Map([['arrays', 'Arrays']]);
    expect(settingsLine({ topics: ['arrays', 'math'], difficulty: 'medium', problem_count: 1, minutes: 30, rated: false }, names)).toBe('Arrays, math. Medium, 1 problem, 30 minutes, unrated.');
  });
});

describe('errors', () => {
  it('knows a blocked student', () => {
    expect(isBlocked(new ApiError(403, 'battle_blocked', 'x'))).toBe(true);
    expect(isBlocked(new ApiError(403, 'not_host', 'x'))).toBe(false);
  });
});

describe('watchRoom', () => {
  const room = {} as Room;
  it('reads at once and ends on a 404', async () => {
    const seen: string[] = [];
    let calls = 0;
    const stop = watchRoom(
      'K7Q2',
      { room: () => seen.push('room'), error: (e) => seen.push(`error ${(e as ApiError).status}`) },
      async () => {
        calls++;
        if (calls === 1) return room;
        throw new ApiError(404, 'not_found', 'gone');
      },
    );
    await new Promise((r) => setTimeout(r, 20));
    stop();
    expect(seen).toEqual(['room']);
    expect(calls).toBe(1);
  });
  it('ends at once on a 404 answer', async () => {
    const seen: string[] = [];
    const stop = watchRoom('K7Q2', { room: () => undefined, error: (e) => seen.push(`error ${(e as ApiError).status}`) }, async () => {
      throw new ApiError(404, 'not_found', 'gone');
    });
    await new Promise((r) => setTimeout(r, 20));
    stop();
    expect(seen).toEqual(['error 404']);
  });
  it('does not report after stop()', async () => {
    let calls = 0;
    const seen: string[] = [];
    const stop = watchRoom('K7Q2', { room: () => seen.push('room'), error: () => undefined }, async () => {
      calls++;
      return room;
    });
    stop();
    await new Promise((r) => setTimeout(r, 10));
    expect(calls).toBe(1);
    expect(seen).toEqual([]);
  });
});
