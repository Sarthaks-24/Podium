import { describe, expect, it } from 'vitest';
import {
  actorText,
  endedChange,
  endedItems,
  endedRaisesPoints,
  feedQuery,
  pinPath,
  SITE_ACTIONS,
  siteAuditSummary,
  updateEffect,
} from './history';

describe('pins', () => {
  it('names the update and says what it does', () => {
    expect(pinPath(4, 'A')).toBe('/api/admin/contests/4/problems/A/revision');
    expect(updateEffect({ label: 'A', update_statement_only: true })).toBe(
      'Students get the edited problem A the next time they open it. Only the statement changed, so no submission is judged again.',
    );
    expect(updateEffect({ label: 'B', update_statement_only: false })).toMatch(/judge the problem again afterwards/);
  });

});

describe('an update on an ended contest', () => {
  const existing = { problems: [{ label: 'A', from: [40, 60], to: [30, 70] }], students: 1 };

  it('reads the 409 detail and lists what changes', () => {
    const change = endedChange('ended_scores_change', existing);
    expect(change).toEqual({ problems: [{ label: 'A', from: [40, 60], to: [30, 70] }], students: 1 });
    expect(endedItems(change!)).toEqual(['Problem A: points per part 40, 60 become 30, 70 (total 100 to 100).']);
  });

  it('tells a raise from a lowering', () => {
    expect(endedRaisesPoints(endedChange('ended_scores_change', existing)!)).toBe(true);
    const lowered = { problems: [{ label: 'A', from: [50, 50], to: [40, 50] }], students: 1 };
    expect(endedRaisesPoints(endedChange('ended_scores_change', lowered)!)).toBe(false);
  });

  it('ignores every other error', () => {
    expect(endedChange('conflict', existing)).toBeNull();
    expect(endedChange('ended_scores_change', null)).toBeNull();
  });
});

describe('site audit (People History)', () => {
  const row = (action: string, details: Record<string, unknown>, subject = 'ta@college.edu') => ({ action, details, subject_email: subject });

  it('writes one past-tense sentence per action', () => {
    expect(siteAuditSummary(row('role_granted', { role: 'organiser', from_role: 'student' }))).toBe('Made ta@college.edu an organiser');
    expect(siteAuditSummary(row('role_granted', { role: 'owner', from_role: 'organiser' }))).toBe('Changed ta@college.edu from organiser to owner');
    expect(siteAuditSummary(row('role_granted', { role: 'admin', from_role: 'none' }))).toBe('Made ta@college.edu an admin');
    expect(siteAuditSummary(row('role_granted', { role: 'admin', from_role: 'organiser' }))).toBe('Changed ta@college.edu from organiser to admin');
    expect(siteAuditSummary(row('role_revoked', { from_role: 'organiser', sessions_ended: 2 }))).toBe('Removed ta@college.edu as organiser; 2 sessions ended');
    expect(siteAuditSummary(row('domain_added', { domain: 'college.edu' }, ''))).toBe('Allowed @college.edu to sign in');
    expect(siteAuditSummary(row('domain_removed', { domain: 'cs.college.edu', sessions_ended: 0 }, ''))).toBe('Removed @cs.college.edu from the allowed list');
    expect(siteAuditSummary(row('account_disabled', { sessions_ended: 1 }))).toBe('Disabled ta@college.edu; 1 session ended');
    expect(siteAuditSummary(row('account_enabled', {}))).toBe('Enabled ta@college.edu');
    expect(siteAuditSummary(row('sessions_ended', { count: 3 }))).toBe('Ended 3 sessions of ta@college.edu');
    expect(siteAuditSummary(row('google_reset', { sessions_ended: 0 }))).toBe('Reset the Google account link of ta@college.edu');
    expect(siteAuditSummary(row('mode_changed', { from: 'testing', to: 'production', sessions_ended: 4 }, ''))).toBe(
      'The server started in production mode (was testing); 4 sessions ended',
    );
    expect(siteAuditSummary(row('settings_changed', { fields: ['name'] }, ''))).toBe("Changed the organisation's name");
    expect(siteAuditSummary(row('settings_changed', { fields: ['name', 'phone', 'contact_email'] }, ''))).toBe(
      "Changed the organisation's name, phone and contact email",
    );
    expect(siteAuditSummary(row('user_forgotten', { user_id: 7 }, ''))).toBe("Erased account 7 at the person's request");
    expect(siteAuditSummary(row('problem_deleted', { problem_id: 4, slug: 'two-sum' }, ''))).toBe('Deleted problem two-sum');
    expect(siteAuditSummary(row('keep_signed_in_changed', { sessions_ended: 0 }, ''))).toBe('Changed who stays signed in');
    expect(siteAuditSummary(row('keep_signed_in_changed', { sessions_ended: 2 }, ''))).toBe('Changed who stays signed in; 2 sessions ended');
    expect(SITE_ACTIONS.some((a) => a.id === 'keep_signed_in_changed')).toBe(true);
    expect(SITE_ACTIONS.some((a) => a.id === 'problem_deleted')).toBe(true);
    for (const id of ['ban_made', 'ban_lifted', 'problem_accepted', 'problem_acceptance_withdrawn', 'problem_tags_removed']) {
      expect(SITE_ACTIONS.some((a) => a.id === id)).toBe(true);
    }
    expect(siteAuditSummary(row('ban_made', { scope: 'battles', sessions_ended: 0 }))).toBe('Banned ta@college.edu (battles)');
    expect(siteAuditSummary(row('ban_lifted', { scope: 'battles' }))).toBe('Lifted the battles ban of ta@college.edu');
    expect(siteAuditSummary(row('problem_accepted', { slug: 'two-sum' }, ''))).toBe('Accepted problem two-sum without review');
    expect(siteAuditSummary(row('problem_acceptance_withdrawn', { slug: 'two-sum' }, ''))).toBe('Withdrew acceptance of problem two-sum');
    expect(siteAuditSummary(row('problem_tags_removed', { tag: 'dp', count: 2 }, ''))).toBe('Removed tag "dp" from 2 problems');
    // A later release may add actions; they show by name.
    expect(siteAuditSummary(row('something_new', {}, ''))).toBe('something_new');
  });

  it('names the actor, or the server', () => {
    expect(actorText({ user_id: 1, email: 'priya@college.edu', role: 'owner' })).toBe('priya@college.edu (Owner)');
    expect(actorText(null)).toBe('The server');
  });

  it('leaves empty filters out of the query', () => {
    expect(feedQuery({ page: 1, action: '', q: 'ta' })).toBe('?page=1&q=ta');
    expect(feedQuery({ action: '' })).toBe('');
  });
});
