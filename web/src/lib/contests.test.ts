import { describe, expect, it } from 'vitest';
import {
  AUDIT_ACTIONS,
  CONTEST_EVENTS,
  allowedLanguages,
  anyExamOption,
  auditSummary,
  examLine,
  examRules,
  recordedText,
  clockMilestone,
  formatCountdown,
  formatMinutes,
  formatSpan,
  fromLocalInput,
  isForContest,
  labelFor,
  lengthText,
  listCountdown,
  organiserHome,
  organiserOrder,
  studentState,
  studentStateWord,
  orderedContests,
  rulesSentences,
  bannerItems,
  bannerLead,
  markMessagesRead,
  pinnedContest,
  messagesReadAt,
  startLine,
  studentPhase,
  toLocalInput,
  type Contest,
  type ContestSummary,
} from './contests';

const MIN = 60_000;
const T = 1_800_000_000_000;

function summary(over: Partial<ContestSummary> = {}): ContestSummary {
  return {
    slug: 'week-6',
    title: 'Week 6',
    starts_at: T,
    ends_at: T + 120 * MIN,
    problem_count: 3,
    state: 'live',
    my_score: null,
    my_window: null,
    ...over,
  };
}

function contest(over: Partial<Contest> = {}): Contest {
  return {
    ...summary(),
    id: 4,
    description_md: '',
    rules: {
      min_gap_s: 30,
      max_per_problem: 15,
      unlimited_submissions: false,
      languages: ['cpp17', 'python3'],
      freeze_minutes: 30,
    },
    honour_text: '',
    problems: null,
    announcements: [],
    my_clarifications: [],
    public_clarifications: [],
    editorial_md: null,
    server_now: T,
    accepted: false,
    organiser: false,
    organised_by: [],
    ...over,
  };
}

describe('countdowns', () => {
  it('formats a clock with hours, rounding seconds up and never going negative', () => {
    expect(formatCountdown(4_368_000)).toBe('01:12:48');
    expect(formatCountdown(999)).toBe('00:00:01');
    expect(formatCountdown(0)).toBe('00:00:00');
    expect(formatCountdown(-5000)).toBe('00:00:00');
    expect(formatCountdown(100 * 3_600_000)).toBe('100:00:00');
  });

  it('describes spans coarsely', () => {
    expect(formatSpan(2 * 86_400_000 + 4 * 3_600_000 + 5 * MIN)).toBe('2 d 4 h');
    expect(formatSpan(86_400_000)).toBe('1 d');
    expect(formatSpan(3 * 3_600_000 + 12 * MIN)).toBe('3 h 12 min');
    expect(formatSpan(32 * MIN)).toBe('32 min');
    expect(formatSpan(40_000)).toBe('40 s');
  });

  it('formats lengths in minutes', () => {
    expect(formatMinutes(150)).toBe('2 h 30 min');
    expect(formatMinutes(45)).toBe('45 min');
    expect(formatMinutes(60)).toBe('1 h');
    expect(lengthText(summary())).toBe('2 h');
  });

  it('announces milestones once as they are crossed', () => {
    expect(clockMilestone(31 * MIN, 30 * MIN)).toBe('30 minutes left.');
    expect(clockMilestone(30 * MIN, 29 * MIN)).toBeNull();
    expect(clockMilestone(10 * MIN + 1, 10 * MIN - 1)).toBe('10 minutes left.');
    expect(clockMilestone(61_000, 59_000)).toBe('1 minute left.');
    expect(clockMilestone(500, 0)).toBe('Time is up. Your submissions are saved.');
    expect(clockMilestone(0, -1000)).toBeNull();
    // A long jump (a sleeping laptop) names the smallest crossed.
    expect(clockMilestone(31 * MIN, 4 * MIN)).toBe('30 minutes left.');
  });

  it('picks the list countdown by state', () => {
    expect(listCountdown(summary({ state: 'upcoming' }), T - 5 * MIN)).toEqual({ lead: 'Starts in', ms: 5 * MIN, after: '' });
    expect(listCountdown(summary(), T + 20 * MIN)).toEqual({ lead: 'Ends in', ms: 100 * MIN, after: '' });
    expect(listCountdown(summary({ state: 'ended' }), T + 200 * MIN)).toBeNull();
    // A personal extension counts to the student's own end.
    expect(listCountdown(summary({ my_window: { started_at: T, ends_at: T + 130 * MIN } }), T)).toEqual({ lead: 'Ends in', ms: 130 * MIN, after: '' });
  });

  it('reads a frozen contest as live for students, with the freeze in the countdown', () => {
    expect(studentStateWord('frozen')).toBe('Live');
    expect(studentStateWord('practice')).toBe('Practice');
    expect(studentState('frozen')).toBe('live');
    expect(listCountdown(summary({ state: 'frozen' }), T + 100 * MIN)).toEqual({ lead: 'Ends in', ms: 20 * MIN, after: ', newest results hidden' });
  });
});

describe('the banner queue', () => {
  const q = (id: number, answered_at: number | null, pub: boolean, answer = 'Yes.') => ({
    id, problem_label: 'B', question: 'Zero length?', answer, public: pub, created_at: 1, answered_at,
  });
  it('adds answers given to everyone, newest first, and skips own and old ones', () => {
    const items = bannerItems(
      {
        announcements: [{ id: 3, body_md: 'Problem A fixed.', created_at: 500 }],
        my_clarifications: [q(10, 600, true)],
        public_clarifications: [q(10, 600, true), q(11, 700, true), q(12, 50, true), q(13, null, true, '')],
      },
      new Set(),
      100,
    );
    expect(items.map((i) => [i.key, i.kind])).toEqual([
      ['c11', 'public'],
      ['c10', 'answer'],
      ['a3', 'announcement'],
    ]);
    expect(bannerItems({ announcements: [], my_clarifications: [], public_clarifications: [q(11, 700, true)] }, new Set(['c11']), 0)).toEqual([]);
    expect(bannerLead('public')).toBe('An organiser answered a question for everyone');
    expect(bannerLead('answer')).toBe('An organiser answered your question');
  });
});

describe('the pinned contest on Your contests', () => {
  it('features a contest the student can enter or took part in, never one they missed', () => {
    const missed = { slug: 'week-8', state: 'ended' as const, my_score: null };
    const mine = { slug: 'week-7', state: 'practice' as const, my_score: 140 };
    const next = { slug: 'week-9', state: 'upcoming' as const, my_score: null };
    expect(pinnedContest([missed, mine])?.slug).toBe('week-7');
    expect(pinnedContest([next, missed, mine])?.slug).toBe('week-9');
    expect(pinnedContest([{ slug: 'now', state: 'live' as const, my_score: null }, mine])?.slug).toBe('now');
    expect(pinnedContest([missed])).toBeNull();
  });
});

describe('messages read time', () => {
  function memory(): Pick<Storage, 'getItem' | 'setItem'> & { data: Map<string, string> } {
    const data = new Map<string, string>();
    return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v) };
  }

  it('shows a message older than the page load but newer than the last read', () => {
    const store = memory();
    markMessagesRead('week-6', 1_000, store);
    const pageLoadedAt = 5_000;
    const items = bannerItems(
      {
        announcements: [
          { id: 1, body_md: 'Old news.', created_at: 900 },
          { id: 2, body_md: 'Sample 2 of B is fixed.', created_at: 3_000 },
        ],
        my_clarifications: [{ id: 7, problem_label: 'A', question: 'Is n at most 10?', answer: 'Yes.', public: false, created_at: 2_000, answered_at: 4_000 }],
      },
      new Set(),
      messagesReadAt('week-6', store),
    );
    expect(items.map((i) => i.key)).toEqual(['c7', 'a2']);
    expect(items.every((i) => i.at < pageLoadedAt)).toBe(true);
  });

  it('starts at zero, never moves back, and survives a broken store', () => {
    const store = memory();
    expect(messagesReadAt('week-6', store)).toBe(0);
    expect(markMessagesRead('week-6', 4_000, store)).toBe(4_000);
    expect(markMessagesRead('week-6', 2_000, store)).toBe(4_000);
    expect(store.data.get('podium-messages-read:week-6')).toBe('4000');
    const broken = {
      getItem: () => {
        throw new Error('blocked');
      },
      setItem: () => {
        throw new Error('blocked');
      },
    };
    expect(messagesReadAt('week-6', broken)).toBe(0);
    expect(markMessagesRead('week-6', 10, broken)).toBe(10);
    expect(messagesReadAt('week-6', null)).toBe(0);
  });
});

describe('organiser order', () => {
  it('puts live and frozen first, then upcoming soonest, then the rest newest', () => {
    const row = (id: number, state: string, starts: number, ends: number) => ({ id, state: state as 'live', starts_at: starts, ends_at: ends });
    const list = [row(1, 'ended', 10, 20), row(2, 'upcoming', 500, 600), row(3, 'frozen', 100, 400), row(4, 'upcoming', 300, 350), row(5, 'practice', 30, 40), row(6, 'live', 90, 200)];
    expect(organiserOrder(list).map((c) => c.id)).toEqual([6, 3, 4, 2, 5, 1]);
  });
});

describe('organiserHome', () => {
  it('opens a draft on Setup, an upcoming or live contest on Live and an ended one on Results', () => {
    expect(organiserHome({ id: 4, state: 'upcoming', published: false })).toBe('/admin/contests/4');
    expect(organiserHome({ id: 4, state: 'live', published: false })).toBe('/admin/contests/4');
    expect(organiserHome({ id: 4, state: 'upcoming', published: true })).toBe('/admin/contests/4/console');
    expect(organiserHome({ id: 4, state: 'frozen', published: true })).toBe('/admin/contests/4/console');
    expect(organiserHome({ id: 4, state: 'ended', published: true })).toBe('/admin/contests/4/results');
    expect(organiserHome({ id: '4', state: 'practice', published: true })).toBe('/admin/contests/4/results');
  });
});

describe('student phase and window maths', () => {
  it('walks a fixed-start contest from upcoming to after', () => {
    const c = contest();
    expect(studentPhase(c, T - 1)).toBe('upcoming');
    expect(studentPhase(c, T)).toBe('ready');
    const started = contest({ my_window: { started_at: T, ends_at: T + 120 * MIN }, accepted: true });
    expect(studentPhase(started, T + 10 * MIN)).toBe('during');
    expect(studentPhase(started, T + 120 * MIN)).toBe('after');
    expect(studentPhase(c, T + 120 * MIN)).toBe('after');
  });

  it('keeps a fixed window closed until the honour code is accepted', () => {
    const shown = contest({ my_window: { started_at: T, ends_at: T + 120 * MIN }, accepted: false });
    expect(studentPhase(shown, T + MIN)).toBe('ready');
  });

  it('writes the rules as sentences', () => {
    const lines = rulesSentences(contest());
    expect(lines[0]).toBe('Everyone starts together and has 2 h.');
    expect(lines.join(' ')).toContain('Each problem adds up your best result on every subtask across your submissions.');
    expect(lines.join(' ')).toContain('Languages: C++17, Python 3.');
    expect(lines.at(-1)).toBe('The standings freeze 30 min before the end; later results appear after the contest.');
    const open = rulesSentences(contest({ rules: { ...contest().rules, freeze_minutes: 0 } }));
    expect(open.join(' ')).not.toContain('freeze');
  });

  it('says unlimited submissions use the wait across problems', () => {
    const lines = rulesSentences(contest({ rules: { ...contest().rules, unlimited_submissions: true } }));
    expect(lines).toContain('You can submit as often as you like, one submission every 30 s across all problems.');
  });

  it('teaches Run and Submit right after the timing', () => {
    const lines = rulesSentences(contest());
    expect(lines.slice(1, 4)).toEqual([
      'Run tries your code on the examples in the statement. It never counts.',
      'Submit grades your code on hidden tests, in parts called subtasks.',
      'A later, worse submission never lowers your score.',
    ]);
  });

  it('never promises hidden tests during a contest', () => {
    expect(rulesSentences(contest()).join(' ')).toContain('never the hidden inputs or outputs');
  });

  it('says the time of a late arrival is already running', () => {
    const c = contest();
    expect(startLine(c, c.starts_at - MIN)).toEqual({ kind: 'before', ms: MIN });
    expect(startLine(c, c.starts_at + MIN)).toEqual({ kind: 'late', ms: 119 * MIN });
  });
});

describe('lists, labels and events', () => {
  it('orders live first, then upcoming soonest, then past newest', () => {
    const list = orderedContests({
      live: [summary({ slug: 'l' })],
      upcoming: [summary({ slug: 'u2', starts_at: T + 2 }), summary({ slug: 'u1', starts_at: T + 1 })],
      past: [summary({ slug: 'p1', ends_at: 1 }), summary({ slug: 'p2', ends_at: 2 })],
    });
    expect(list.map((c) => c.slug)).toEqual(['l', 'u1', 'u2', 'p2', 'p1']);
  });

  it('labels problems A to Z then AA', () => {
    expect([0, 1, 25, 26, 27].map(labelFor)).toEqual(['A', 'B', 'Z', 'AA', 'AB']);
  });

  it('filters languages to the contest list', () => {
    expect(allowedLanguages(['python3']).map((l) => l.id)).toEqual(['python3']);
    expect(allowedLanguages([]).length).toBe(4);
  });

  it('matches events by contest id or slug', () => {
    expect(isForContest({ contest: 4 }, { id: 4, slug: 'w' })).toBe(true);
    expect(isForContest({ contest: 'w' }, { slug: 'w' })).toBe(true);
    expect(isForContest({ contest: 5 }, { id: 4, slug: 'w' })).toBe(false);
    expect(isForContest({ version: 2 }, { slug: 'w' })).toBe(true);
    expect(isForContest(null, { slug: 'w' })).toBe(false);
  });

  it('round-trips datetime-local values', () => {
    const ms = new Date(2026, 9, 18, 18, 30).getTime();
    expect(toLocalInput(ms)).toBe('2026-10-18T18:30');
    expect(fromLocalInput('2026-10-18T18:30')).toBe(ms);
    expect(fromLocalInput('tomorrow')).toBeNull();
  });
});

describe('auditSummary', () => {
  it('names revision moves (v1.2.0)', () => {
    expect(auditSummary({ action: 'revision', details: { label: 'A', from_rev: 2, to_rev: 3, statement_changed: true, judging_changed: false } })).toBe(
      'Moved problem A from revision 2 to revision 3 (statement changed)',
    );
    expect(auditSummary({ action: 'revision', details: { label: 'B', from_rev: 1, to_rev: 2, statement_changed: false, judging_changed: true } })).toContain('(tests changed)');
  });

  it('names an update that changed final scores', () => {
    expect(
      auditSummary({ action: 'ended_repin', details: { label: 'A', from_rev: 2, to_rev: 3, points_from: [40, 60], points_to: [30, 70] } }),
    ).toBe('Moved problem A from revision 2 to revision 3 after the contest ended; points per part 40, 60 became 30, 70');
  });

  it('names a locked code change by its setting', () => {
    expect(auditSummary({ action: 'settings', details: { changes: { locked_code: { from: 'shown', to: 'hidden' } } } })).toBe(
      'Changed locked code from shown to hidden',
    );
  });

  it('names each change in the past tense', () => {
    expect(
      auditSummary({
        action: 'settings',
        details: {
          changes: {
            freeze_minutes: { from: 0, to: 10 },
            graded: { from: true, to: false },
            languages: { from: ['cpp17'], to: [] },
          },
        },
      }),
    ).toBe('Changed freeze from 0 to 10; graded from yes to no; languages from cpp17 to none');
    expect(auditSummary({ action: 'extension', details: { email: 'asha@college.edu', minutes: 20, reason: 'laptop crashed' } })).toBe(
      'Gave asha@college.edu 20 extra minutes (laptop crashed)',
    );
    // Without the email and reason (organisers only see the name), the name comes from the console's list.
    expect(auditSummary({ action: 'extension', details: { user_id: 7, minutes: 15 } }, new Map([[7, 'Asha Rao']]))).toBe('Gave Asha Rao 15 extra minutes');
    expect(auditSummary({ action: 'extension', details: { user_id: 7, minutes: 15 } })).toBe('Gave user 7 15 extra minutes');
    expect(auditSummary({ action: 'extension', details: { email: 'asha@college.edu', minutes: 0 } })).toBe(
      'Removed the extension for asha@college.edu',
    );
    // v1.4.0: the row says whether a reason was written, never the reason.
    expect(auditSummary({ action: 'extension', details: { user_id: 7, minutes: 15, reason_given: true } }, new Map([[7, 'Asha Rao']]))).toBe(
      'Gave Asha Rao 15 extra minutes, with a reason (see Extra time)',
    );
    expect(auditSummary({ action: 'extension', details: { user_id: 7, minutes: 15, reason_given: false } }, new Map([[7, 'Asha Rao']]))).toBe(
      'Gave Asha Rao 15 extra minutes, without a reason',
    );
    expect(auditSummary({ action: 'integrity_decision', details: { user_id: 7, decision: 'excluded' } }, new Map([[7, 'Asha Rao']]))).toBe(
      'Recorded an integrity decision about Asha Rao: excluded from this contest',
    );
    expect(auditSummary({ action: 'rejudge', details: { problem_label: 'B', queued: 1 } })).toBe('Judged problem B again (1 submission)');
    expect(auditSummary({ action: 'rejudge', details: { submission_id: 42, queued: 1 } })).toBe('Judged submission 42 again');
    expect(auditSummary({ action: 'problems', details: { from: [], to: [{ label: 'A' }, { label: 'B' }] } })).toBe('Set the problems to A, B');
    expect(auditSummary({ action: 'ai_problem', details: { label: 'B', reason: 'Checked by hand.' } })).toBe(
      'Graded AI problem B as written: Checked by hand.',
    );
    expect(auditSummary({ action: 'editorial', details: { published: true, was_published: false } })).toBe('Published the editorial');
    expect(auditSummary({ action: 'pause', details: {} })).toBe('Paused judging');
    expect(auditSummary({ action: 'something_new', details: {} })).toBe('something_new');
  });
});

describe('exam options', () => {
  it('says nothing when none is on', () => {
    expect(examLine(null)).toBe('');
    expect(examLine({ full_screen: false, block_paste: false })).toBe('');
    expect(anyExamOption({})).toBe(false);
    expect(rulesSentences(contest()).join(' ')).not.toContain('This contest');
  });

  it('names every measure that is on in one line', () => {
    expect(examLine({ block_paste: true })).toBe('This contest blocks pasting into the editor.');
    expect(examLine({ block_paste: true, full_screen: true })).toBe(
      'This contest blocks pasting into the editor and opens in full screen, counting each time you leave it.',
    );
    expect(examLine({ full_screen: true, count_focus: true, block_paste: true, block_copy: true })).toBe(
      'This contest blocks pasting into the editor, blocks selecting and copying the statement, opens in full screen, counting each time you leave it, and counts each time you switch tabs or leave the page.',
    );
    const rules = { ...contest().rules, block_copy: true };
    expect(rulesSentences(contest({ rules }))).toContain('This contest blocks selecting and copying the statement.');
  });

  it('gives the feed the counts of the measures that are on', () => {
    const row = { pasted_chars: 12, focus_losses: 1, fullscreen_exits: 2 };
    expect(recordedText(row, { block_paste: true })).toBe('Pasted 12 characters');
    expect(recordedText(row, { count_focus: true, full_screen: true })).toBe('Pasted 12 characters, left the page 1 time, left full screen 2 times');
    expect(recordedText({}, { full_screen: true })).toBe('Pasted 0 characters, left full screen 0 times');
  });
});

describe('examRules', () => {
  it('names the limit, singular, zero and record only', () => {
    expect(examRules({ exam_exit_limit: 3 })[1]).toBe('Leaving full screen more than 3 times ends your attempt.');
    expect(examRules({ exam_exit_limit: 1 })[1]).toBe('Leaving full screen more than 1 time ends your attempt.');
    expect(examRules({ exam_exit_limit: 0 })[1]).toBe('Leaving full screen ends your attempt.');
    expect(examRules({ exam_exit_limit: 3, exam_on_limit: 'record' })[1]).toBe('Exits are recorded. Nothing ends your attempt.');
  });

  it('includes Do not disturb items for non-exempt students and omits them when exempt', () => {
    const nonExempt = examRules({ exam_exit_limit: 3 }, false);
    expect(nonExempt[3]).toBe('Switching to another app or window, leaving full screen, or clicking a notification counts as an exit. Turn on Do not disturb before you start.');
    expect(nonExempt[4]).toBe('On Windows, press the Windows key and N together, then turn on Do not disturb. On a Mac, open Control Centre and turn on a Focus.');
    const exempt = examRules({ exam_exit_limit: 3 }, true);
    expect(exempt.some((line) => line.includes('Do not disturb'))).toBe(false);
  });

  it('inserts the F4 side panel rule at index 5 for flag and cover, and omits it for off and exempt', () => {
    const flag = examRules({ exam_exit_limit: 3 }, false, 'flag');
    expect(flag).toHaveLength(9);
    expect(flag[5]).toBe('Close Gemini and any other assistant panel or window before you start. A side panel left open in full screen is recorded for staff review.');
    expect(flag[6]).toBe('Pasting is blocked.');

    const cover = examRules({ exam_exit_limit: 3 }, false, 'cover');
    expect(cover).toHaveLength(9);
    expect(cover[5]).toBe(
      'Close Gemini and any other assistant panel or window before you start. A side panel left open in full screen blocks the page and is recorded for staff review.',
    );

    const off = examRules({ exam_exit_limit: 3 }, false, 'off');
    expect(off).toHaveLength(8);
    expect(off[5]).toBe('Pasting is blocked.');

    const exempt = examRules({ exam_exit_limit: 3 }, true, 'cover');
    expect(exempt).toHaveLength(3);
    expect(exempt.some((l) => l.includes('Gemini'))).toBe(false);
  });
});

describe('E1 contest audit labels', () => {
  it('labels ban, ban_lifted, exam_allowance and unlimited_submissions', () => {
    for (const id of ['ban', 'ban_lifted', 'exam_allowance', 'exam_flag_reviewed', 'exam_flag_edited', 'exam_panel_mode']) {
      expect(AUDIT_ACTIONS.some((a) => a.id === id)).toBe(true);
    }
    const names = new Map([[7, 'Asha Rao']]);
    expect(auditSummary({ action: 'ban', details: { user_id: 7 } }, names)).toBe('Banned Asha Rao from this contest');
    expect(auditSummary({ action: 'ban_lifted', details: { user_id: 7 } }, names)).toBe('Lifted the contest ban of Asha Rao');
    expect(auditSummary({ action: 'exam_allowance', details: { user_id: 7, previous: 1, exits: 3 } }, names)).toBe(
      'Changed exits allowed for Asha Rao from 1 to 3',
    );
    expect(auditSummary({ action: 'settings', details: { changes: { unlimited_submissions: { from: false, to: true } } } })).toBe(
      'Changed unlimited submissions from no to yes',
    );
    expect(auditSummary({ action: 'exam_flag_reviewed', details: { user_id: 7, state: 'approved' } }, names)).toBe(
      'Approved suspicious flag for Asha Rao',
    );
    expect(auditSummary({ action: 'exam_flag_reviewed', details: { user_id: 7, state: 'declined' } }, names)).toBe(
      'Disagreed with suspicious flag for Asha Rao',
    );
    expect(auditSummary({ action: 'exam_flag_edited', details: { user_id: 7, from: 'approved', to: 'declined' } }, names)).toBe(
      'Edited suspicious flag review for Asha Rao from approved to disagreed',
    );
    expect(auditSummary({ action: 'exam_panel_mode', details: { from: 'flag', to: 'cover' } }, names)).toBe(
      'Changed side panel check from flag for review to block and flag',
    );
    expect(
      auditSummary({
        action: 'settings',
        details: { changes: { flag_policy: { from: 'review', to: 'decline' }, panel_mode: { from: 'flag', to: 'off' } } },
      }),
    ).toBe('Changed incoming flags from review each flag to disagree automatically; side panel check from flag for review to off');
  });

  it('formats seb_settings objects and all SEB audit actions (DR-23)', () => {
    for (const id of ['seb_run_password_reveal', 'seb_file_download', 'seb_master_confirmed']) {
      expect(AUDIT_ACTIONS.some((a) => a.id === id)).toBe(true);
    }
    const names = new Map([[7, 'Asha Rao']]);
    const summary = auditSummary({
      action: 'settings',
      details: {
        changes: {
          seb_settings: {
            from: { block_vm: true, allow_second_screen: false, allow_external_clipboard: false },
            to: { block_vm: false, allow_second_screen: true, allow_external_clipboard: true },
          },
        },
      },
    });
    expect(summary).not.toContain('[object Object]');
    expect(summary).toContain('block virtual machines');
    expect(summary).toContain('allow a second screen');
    expect(summary).toContain('allow outside clipboard');

    expect(auditSummary({ action: 'seb_run_password_reveal', details: { user_id: 7 } }, names)).toBe(
      'Showed the Safe Exam Browser run password for Asha Rao',
    );
    expect(auditSummary({ action: 'seb_file_download', details: { settings_version: 1, froze_master: true } })).toBe(
      'Downloaded the Safe Exam Browser file (locked master code)',
    );
    expect(auditSummary({ action: 'seb_file_download', details: { settings_version: 2, froze_master: false } })).toBe(
      'Downloaded the Safe Exam Browser file',
    );
    expect(auditSummary({ action: 'seb_master_confirmed', details: {} })).toBe(
      'Confirmed holding the Safe Exam Browser master code',
    );
    expect(AUDIT_ACTIONS.some((a) => a.id === 'exam_finished')).toBe(true);
    expect(auditSummary({ action: 'exam_finished', details: { user_id: 7 } }, names)).toBe('Asha Rao finished the exam');
  });
});

describe('CONTEST_EVENTS', () => {
  it('subscribes to seb_waiver so live browser-mode and turn-off updates reach students', () => {
    expect(CONTEST_EVENTS).toContain('seb_waiver');
  });
});
