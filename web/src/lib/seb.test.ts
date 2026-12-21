import { describe, expect, it } from 'vitest';
import {
  compareExamStudents,
  examStateLine,
  inExamCount,
  plainFlagDetail,
  SEB_STAFF_EVENTS,
  sebEventForContest,
  sebFlagText,
  sebOpenLink,
  sebStateLine,
  studentAttention,
  studentStatus,
  stuckReason,
  UNUSED_FOR_MS,
  type ExamStudentRow,
  type SEBRun,
} from './seb';

const base: SEBRun = {
  user_id: 1, name: 'Asha Rao', email: 'asha@college.edu', made_at: 0, used_at: null, ended_at: null,
  has_password: true, key_unverified: false, seb_version: '', live: false, last_seen_at: null, login_wait_s: 0,
  reconnects_used: 0, reconnect_limit: 2,
};
const t = (ms: number) => `t${ms}`;

function makeRow(over: Partial<ExamStudentRow> = {}): ExamStudentRow {
  return {
    user_id: 1,
    name: 'Asha Rao',
    email: 'asha@college.edu',
    state: 'in',
    exits: 0,
    allowed: 3,
    last_exit_at: 0,
    signs: 0,
    ended: false,
    ended_at: 0,
    exempt: false,
    seb_browser_mode: false,
    run: null,
    pending_flags: 0,
    ...over,
  };
}

describe('stuckReason', () => {
  it('leaves a fresh unused run and a live session alone', () => {
    expect(stuckReason(base, 1000, t)).toBeNull();
    expect(stuckReason({ ...base, used_at: 5, live: true, last_seen_at: 9 }, 10, t)).toBeNull();
  });
  it('names a run password that never reached Safe Exam Browser', () => {
    expect(stuckReason(base, UNUSED_FOR_MS, t)).toEqual({ reason: 'Run password made, Safe Exam Browser never signed in.', fix: 'browser-mode' });
  });
  it('offers the run password when sign-in keeps failing', () => {
    expect(stuckReason({ ...base, login_wait_s: 10 }, 1000, t)?.fix).toBe('reveal');
  });
  it('says no signal since time, never heartbeats, quit or left', () => {
    const s = stuckReason({ ...base, used_at: 5, live: false, last_seen_at: 42 }, 1000, t);
    expect(s?.reason).toBe('No signal since t42.');
    expect(s?.reason).not.toMatch(/heartbeat|quit|left/i);
  });
  it('offers one more reconnect when none are left', () => {
    const s = stuckReason({ ...base, reconnects_used: 2, reconnect_limit: 2 }, 1000, t);
    expect(s?.raise).toBe(true);
    expect(s?.reason).toContain('Ask room staff');
  });
  it('ignores ended runs', () => {
    expect(stuckReason({ ...base, ended_at: 9 }, UNUSED_FOR_MS * 2, t)).toBeNull();
  });
});

describe('copy', () => {
  it('names every flag kind in plain words without mentioning exit PIN or Config Key', () => {
    for (const k of ['seb_second_login', 'seb_relaunch_no_pin', 'seb_environment', 'seb_not_in_seb']) {
      expect(sebFlagText(k)).not.toBe(k);
      expect(sebFlagText(k)).not.toMatch(/pin|config key/i);
    }
    expect(sebFlagText('seb_environment')).toBe('Safe Exam Browser settings do not match');
  });
  it('writes one sentence of state without jargon', () => {
    expect(sebStateLine({ runs: [{ ...base, used_at: 1 }], key_unverified: 2 }, 3)).toBe(
      '1 signed in to Safe Exam Browser, 3 in browser mode, 2 with mismatched settings.',
    );
  });
  it('replaces jargon in server flag details for staff display', () => {
    expect(plainFlagDetail('Heartbeats stopped at 10:42.')).toBe('No signal since 10:42.');
    expect(plainFlagDetail('Config Key mismatch on login')).toBe('Safe Exam Browser settings do not match on login');
  });
});

describe('sebOpenLink', () => {
  it('builds a sebs link with the token in the path', () => {
    expect(sebOpenLink('podium.example', 'dsa-midsem', 'a_b-c')).toBe('sebs://podium.example/seb/dsa-midsem/file/a_b-c/contest.seb');
  });
});

describe('staff live events', () => {
  it('listens for reconnects and flags', () => {
    expect([...SEB_STAFF_EVENTS]).toEqual(['seb_reconnect', 'seb_flag']);
  });
  it('matches only events for this contest', () => {
    expect(sebEventForContest({ contest_id: 7, user_id: 1 }, '7')).toBe(true);
    expect(sebEventForContest({ contest_id: 8 }, '7')).toBe(false);
    expect(sebEventForContest(null, '7')).toBe(false);
    expect(sebEventForContest({ contest: 'x' }, '7')).toBe(false);
  });
});

describe('staff dashboard rules (H4)', () => {
  it('classifies student status with one label and tone', () => {
    expect(studentStatus(makeRow({ state: 'banned' }), 1000, true, false)).toEqual({ label: 'Banned', tone: 'bad' });
    expect(studentStatus(makeRow({ state: 'finished' }), 1000, true, false)).toEqual({ label: 'Finished', tone: 'muted' });
    expect(studentStatus(makeRow({ ended: true, state: 'ended_early' }), 1000, true, false)).toEqual({ label: 'Ended', tone: 'bad' });
    expect(studentStatus(makeRow({ seb_browser_mode: true }), 1000, true, false)).toEqual({ label: 'Browser mode', tone: 'part' });
    expect(
      studentStatus(makeRow({ run: { ...base, used_at: 5, live: true, last_seen_at: 9 } }), 1000, true, false),
    ).toEqual({ label: 'In the exam', tone: 'ok' });
    expect(
      studentStatus(makeRow({ run: { ...base, used_at: 5, live: false, last_seen_at: 42 } }), 1000, true, false),
    ).toEqual({ label: 'Signal lost', tone: 'bad' });
    expect(
      studentStatus(makeRow({ state: 'not_started', run: { ...base, used_at: null, made_at: 0 } }), 1000, true, false),
    ).toEqual({ label: 'Not signed in', tone: 'wait' });
    expect(
      studentStatus(makeRow({ state: 'not_started', run: null }), 1000, true, false),
    ).toEqual({ label: 'Not started', tone: 'neutral' });
  });

  it('flags needs-attention cases: 0 reconnects (even live), signal lost, never signed in after 10 min, pending flags, ended early', () => {
    const healthy = makeRow({ run: { ...base, used_at: 5, live: true, last_seen_at: 9, reconnects_used: 0, reconnect_limit: 2 } });
    expect(studentAttention(healthy, 1000, true, false, t).needs).toBe(false);

    const zeroLive = makeRow({ run: { ...base, used_at: 5, live: true, last_seen_at: 9, reconnects_used: 2, reconnect_limit: 2 } });
    const zeroLiveAtt = studentAttention(zeroLive, 1000, true, false, t);
    expect(zeroLiveAtt.needs).toBe(true);
    expect(zeroLiveAtt.reason).toContain('0 of 2 reconnects left');

    const signalLost = makeRow({ run: { ...base, used_at: 5, live: false, last_seen_at: 42 } });
    const signalAtt = studentAttention(signalLost, 1000, true, false, t);
    expect(signalAtt.needs).toBe(true);
    expect(signalAtt.reason).toBe('No signal since t42.');

    const neverSignedIn = makeRow({ state: 'not_started', run: { ...base, made_at: 0, used_at: null } });
    expect(studentAttention(neverSignedIn, UNUSED_FOR_MS - 1, true, false, t).needs).toBe(false);
    expect(studentAttention(neverSignedIn, UNUSED_FOR_MS, true, false, t).needs).toBe(true);

    const pendingFlag = makeRow({ run: { ...base, used_at: 5, live: true, last_seen_at: 9 }, pending_flags: 2 });
    const flagAtt = studentAttention(pendingFlag, 1000, true, false, t);
    expect(flagAtt.needs).toBe(true);
    expect(flagAtt.reason).toBe('2 flags waiting.');

    const ended = makeRow({ ended: true, state: 'ended_early' });
    expect(studentAttention(ended, 1000, false, false, t).needs).toBe(true);
  });

  it('sorts needs-attention rows first, then alphabetical by name', () => {
    const rows = [
      makeRow({ user_id: 1, name: 'Chen Wu', run: { ...base, user_id: 1, used_at: 5, live: true, last_seen_at: 9 } }),
      makeRow({ user_id: 2, name: 'Asha Rao', run: { ...base, user_id: 2, used_at: 5, live: true, last_seen_at: 9 } }),
      makeRow({ user_id: 3, name: 'Zoya Ali', run: { ...base, user_id: 3, used_at: 5, live: false, last_seen_at: 42 } }),
      makeRow({ user_id: 4, name: 'Bilal Khan', run: { ...base, user_id: 4, used_at: 5, live: true, last_seen_at: 9, reconnects_used: 2, reconnect_limit: 2 } }),
    ];
    const sorted = [...rows].sort((a, b) => compareExamStudents(a, b, 1000, true, false, t));
    expect(sorted.map((r) => r.name)).toEqual(['Bilal Khan', 'Zoya Ali', 'Asha Rao', 'Chen Wu']);
  });

  it('builds the top state line', () => {
    expect(examStateLine(42, 3, 2)).toBe('42 in the exam, 3 need help, 2 flags waiting');
    expect(examStateLine(1, 1, 1)).toBe('1 in the exam, 1 needs help, 1 flag waiting');
    expect(examStateLine(0, 0, 0)).toBe('0 in the exam, 0 need help, 0 flags waiting');
  });

  it('distinguishes signed-in-only SEB rows from started attempts', () => {
    const signedInOnly = makeRow({
      state: 'not_started',
      run: { ...base, used_at: 5, live: true, last_seen_at: 9 },
    });
    expect(studentStatus(signedInOnly, 1000, true, false)).toEqual({ label: 'Signed in', tone: 'ok' });
    expect(inExamCount([signedInOnly])).toBe(0);
  });
});

describe('student SEB screen state (H3)', () => {
  it('picks one screen per browser and SEB state', async () => {
    const seb = await import('./seb');
    expect(seb.sebStudentScreen('upcoming', false, false)).toBe('browser-start');
    expect(seb.sebStudentScreen('ready', false, false)).toBe('browser-start');
    expect(seb.sebStudentScreen('during', false, false)).toBe('browser-rejoin');
    expect(seb.sebStudentScreen('during', false, true)).toBe('browser-done');
    expect(seb.sebStudentScreen('after', false, false)).toBe('browser-done');
    expect(seb.sebStudentScreen('upcoming', true, false)).toBe('seb-start');
    expect(seb.sebStudentScreen('ready', true, false)).toBe('seb-start');
    expect(seb.sebStudentScreen('during', true, false)).toBe('seb-exam');
    expect(seb.sebStudentScreen('during', true, true)).toBe('seb-exit');
    expect(seb.sebStudentScreen('after', true, false)).toBe('seb-exit');
  });

  it('formats remaining reconnects and tells students to ask room staff at 0', async () => {
    const seb = await import('./seb');
    expect(seb.sebReconnectsLeft(0, 2)).toBe(2);
    expect(seb.sebReconnectsLeft(3, 2)).toBe(0);
    expect(seb.sebReconnectsLine(0, 2)).toBe('2 of 2 reconnects left.');
    expect(seb.sebReconnectsLine(1, 2)).toBe('1 of 2 reconnects left.');
    expect(seb.sebReconnectsLine(2, 2)).toBe('0 of 2 reconnects left. Ask room staff.');
  });

  it('classifies link states as none, open, used or expired', async () => {
    const seb = await import('./seb');
    const now = 10_000;
    expect(seb.sebLinkState(null, now)).toBe('none');
    expect(seb.sebLinkState({ made_at: 1000, file_token: 'tok', file_token_expires_at: 20_000 }, now)).toBe('open');
    expect(seb.sebLinkState({ made_at: 1000, file_token: '', file_token_expires_at: 0, file_used: true }, now)).toBe('used');
    expect(seb.sebLinkState({ made_at: 1000, file_token: '', file_token_expires_at: 0, file_expired: true }, now)).toBe('expired');
    expect(seb.sebLinkState({ made_at: 1000, file_token: 'tok', file_token_expires_at: 5000 }, now)).toBe('expired');
    expect(seb.sebLinkState({ made_at: 1000, file_token: '', file_token_expires_at: 0 }, now)).toBe('used');
  });
});
