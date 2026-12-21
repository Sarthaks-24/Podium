import { describe, expect, it } from 'vitest';
import { SEB_STAFF_EVENTS, sebEventForContest, sebFlagText, sebOpenLink, sebStateLine, stuckReason, UNUSED_FOR_MS, type SEBRun } from './seb';

const base: SEBRun = {
  user_id: 1, name: 'Asha Rao', email: 'asha@college.edu', made_at: 0, used_at: null, ended_at: null,
  has_password: true, key_unverified: false, seb_version: '', live: false, last_seen_at: null, login_wait_s: 0,
  reconnects_used: 0, reconnect_limit: 2,
};
const t = (ms: number) => `t${ms}`;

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
  it('says heartbeats stopped, never quit', () => {
    const s = stuckReason({ ...base, used_at: 5, live: false, last_seen_at: 42 }, 1000, t);
    expect(s?.reason).toBe('Heartbeats stopped at t42.');
    expect(s?.reason).not.toMatch(/quit|left/i);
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
  it('names every flag kind in plain words without mentioning exit PIN', () => {
    for (const k of ['seb_second_login', 'seb_relaunch_no_pin', 'seb_environment', 'seb_not_in_seb']) {
      expect(sebFlagText(k)).not.toBe(k);
      expect(sebFlagText(k)).not.toMatch(/pin/i);
    }
  });
  it('writes one sentence of state', () => {
    expect(sebStateLine({ runs: [{ ...base, used_at: 1 }], key_unverified: 2 }, 3)).toBe('1 signed in to Safe Exam Browser, 3 in browser mode, 2 key unverified.');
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
