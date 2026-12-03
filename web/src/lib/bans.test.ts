import { describe, expect, it } from 'vitest';
import { banMessage, parseBan } from './bans';
import { formatDateTime } from './format';

const END = Date.UTC(2026, 11, 20, 12, 0);

describe('banMessage', () => {
  it('names the scope and the end, in the browser time zone', () => {
    expect(banMessage({ scope: 'site', until: END })).toBe(`Your account is banned until ${formatDateTime(END)}.`);
    expect(banMessage({ scope: 'contests', until: END })).toBe(`You can't take part in contests until ${formatDateTime(END)}.`);
    expect(banMessage({ scope: 'contest', until: END }, 'Week 6 contest')).toBe(`You can't take part in Week 6 contest until ${formatDateTime(END)}.`);
    expect(banMessage({ scope: 'battles', until: END })).toBe(`You can't play battles until ${formatDateTime(END)}.`);
  });
  it('says who lifts a ban with no end', () => {
    expect(banMessage({ scope: 'site', until: null })).toBe('Your account is banned until an admin lifts the ban.');
    expect(banMessage({ scope: 'contests', until: null })).toBe("You can't take part in contests until an admin lifts the ban.");
    expect(banMessage({ scope: 'contest', until: null }, 'Week 6 contest')).toBe("You can't take part in Week 6 contest until the organiser lifts the ban.");
    expect(banMessage({ scope: 'battles', until: null })).toBe("You can't play battles until an admin lifts the ban.");
  });
});

describe('parseBan', () => {
  it('reads a ban object and ignores anything else', () => {
    expect(parseBan({ scope: 'battles', until: 5 })).toEqual({ scope: 'battles', until: 5 });
    expect(parseBan({ scope: 'site', until: null })).toEqual({ scope: 'site', until: null });
    expect(parseBan(null)).toBeNull();
    expect(parseBan({ until: 1 })).toBeNull();
  });
});
