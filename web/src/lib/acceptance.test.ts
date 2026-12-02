import { describe, expect, it } from 'vitest';
import { canAcceptWithoutReview } from './acceptance';

describe('canAcceptWithoutReview', () => {
  it('allows validated AI drafts without a live acceptance', () => {
    expect(canAcceptWithoutReview({ tags: ['AI draft'], validated: true, accepted: false })).toBe(true);
  });

  it('requires validation, the AI draft tag, and no live acceptance', () => {
    expect(canAcceptWithoutReview({ tags: ['AI draft'], validated: false, accepted: false })).toBe(false);
    expect(canAcceptWithoutReview({ tags: ['other'], validated: true, accepted: false })).toBe(false);
    expect(canAcceptWithoutReview({ tags: ['AI draft'], validated: true, accepted: true })).toBe(false);
  });
});
