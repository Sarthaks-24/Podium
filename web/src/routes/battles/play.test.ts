import { describe, expect, it } from 'vitest';
import type { LiveRow } from './api';
import { battleRun, battleSubmission } from './wire';
import { cellShort, cellText, changeText, clockText, fallbackTable, standings, summaryLine, unratedText } from './play';
import { announcement, headline } from '../../lib/workspace';

const row = (name: string, problems: LiveRow['problems'], extra: Partial<LiveRow> = {}): LiveRow => ({ name, left: false, gave_up: false, problems, ...extra });
const solved = (position: number, solve_ms: number, wrong = 0) => ({ position, solved: true, solve_ms, wrong, pending: false });

describe('standings', () => {
  const table = [
    row('Arjun', [solved(1, 300_000)]),
    row('Riya', [solved(1, 100_000), solved(2, 200_000)]),
    row('You', [solved(1, 100_000, 1)]),
    row('Kabir', [solved(1, 300_000)]),
    row('Neel', []),
  ];
  const list = standings(table, [1, 2], 'You');

  it('puts most solved first, then the lower total with penalties', () => {
    expect(list.map((s) => s.row.name)).toEqual(['Riya', 'Arjun', 'Kabir', 'You', 'Neel']);
    expect(list.find((s) => s.me)?.totalMs).toBe(100_000 + 300_000);
  });
  it('shares a place between equal rows, and the next place follows the count', () => {
    expect(list.map((s) => s.place)).toEqual([1, 2, 2, 4, 5]);
  });
  it('fills a missing cell with an empty one', () => {
    expect(list[4].cells).toEqual([
      { position: 1, solved: false, wrong: 0, pending: false },
      { position: 2, solved: false, wrong: 0, pending: false },
    ]);
  });
  it('says your place in a sentence', () => {
    expect(summaryLine(list, 2)).toBe('You are in place 4 of 5, with 1 problem of 2 solved.');
    expect(summaryLine(list.filter((s) => !s.me), 2)).toBe('4 players.');
  });
  it('lists the players of a room before a table has come', () => {
    const rows = fallbackTable({ players: [{ name: 'A', host: true, me: true, left: false, gave_up: false, finished: false, solved: 0 }, { name: 'B', host: false, me: false, left: true, gave_up: false, finished: false, solved: 0 }] });
    expect(rows.map((r) => r.name)).toEqual(['A']);
  });
});

describe('words and times', () => {
  it('writes times as m:ss and h:mm:ss', () => {
    expect(clockText(0)).toBe('0:00');
    expect(clockText(425_000)).toBe('7:05');
    expect(clockText(3_725_000)).toBe('1:02:05');
    expect(clockText(-5)).toBe('0:00');
  });
  it('writes a cell short and in full', () => {
    expect(cellShort({ position: 1, solved: false, wrong: 0, pending: false })).toBe('-');
    expect(cellShort({ position: 1, solved: false, wrong: 2, pending: false })).toBe('-2');
    expect(cellShort({ position: 1, solved: false, wrong: 0, pending: true })).toBe('...');
    expect(cellShort(solved(1, 425_000))).toBe('7:05');
    expect(cellText(solved(1, 425_000, 1))).toBe('Solved at 7:05, 1 wrong before');
    expect(cellText({ position: 1, solved: false, wrong: 0, pending: true })).toBe('Judging');
  });
  it('gives each unrated reason in plain words', () => {
    expect(unratedText('host_chose')).toBe('The host chose an unrated battle.');
    expect(unratedText('admin_ended')).toBe('An admin ended the battle.');
    expect(unratedText('host_ended')).toBe('The host ended the battle early.');
    expect(unratedText('too_few_solvers')).toBe('Fewer than two players solved a problem.');
    expect(unratedText(undefined)).toBe('This battle did not count for ratings.');
  });
  it('signs a rating change', () => {
    expect([changeText(16), changeText(-12), changeText(0)]).toEqual(['+16', '-12', '0']);
  });
});

describe('the battle wire', () => {
  const raw = { id: 4, position: 1, kind: 'submit', language: 'cpp17', state: 'done', verdict: 'WA', solved: false, failing_test: 3, created_at: 1, judged_at: 2 };
  it('reads a Submit as its verdict and failing test only', () => {
    const s = battleSubmission(raw);
    expect(s.subtasks).toEqual([]);
    expect(headline(s).text).toBe('Wrong answer on test 3');
    expect(announcement(s)).toBe('Wrong answer on test 3.');
  });
  it('reads an accepted Submit', () => {
    expect(headline(battleSubmission({ ...raw, verdict: 'AC', solved: true, failing_test: null })).text).toBe('Accepted');
  });
  it('reads a judge error as an error state', () => {
    const s = battleSubmission({ ...raw, verdict: 'judge_error' });
    expect(s.state).toBe('error');
    expect(headline(s).text).toBe('The judge could not finish this submission');
  });
  it('reads a Run with its examples and own input', () => {
    const r = battleRun({ ...raw, kind: 'run', verdict: 'done', results: [{ label: 'Example 1', verdict: 'AC', time_ms: 5, output: '3\n', expected: '3\n' }, { label: 'Your input', verdict: 'OK', time_ms: 4, output: '7\n', expected: null }] });
    expect(r.results.map((x) => x.kind)).toEqual(['sample', 'custom']);
    expect(r.state).toBe('done');
  });
});
