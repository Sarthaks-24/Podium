import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { BATTLE_TOPICS, battleNoteText, topicList } from './battles';

describe('battle topics', () => {
  it('match server/internal/battles/topics.go', () => {
    const go = readFileSync(new URL('../../../server/internal/battles/topics.go', import.meta.url), 'utf8');
    const listed = [...go.matchAll(/\{"([a-z-]+)", "([^"]+)"\}/g)].map((m) => ({ id: m[1], name: m[2] }));
    expect(BATTLE_TOPICS).toEqual(listed);
  });
  it('lists names in list order', () => {
    expect(topicList(['math', 'arrays'])).toBe('Arrays, Math');
    expect(topicList(undefined)).toBe('');
  });
  it('words the add note', () => {
    expect(battleNoteText('running')).toContain('running battle');
    expect(battleNoteText('recent')).toContain('30 days');
    expect(battleNoteText('')).toBe('');
  });
});
