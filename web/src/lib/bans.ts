/**
 * The sentence a banned student reads, from a ban's scope and end (Unix ms,
 * null for no end). The reason is never sent to students. Dates are in the
 * browser's time zone. Shared by the contest page, the battles pages and
 * the sign-in page.
 */
import { formatDateTime } from './format';

export interface BanNote {
  scope: string;
  until: number | null;
}

export function banMessage(ban: BanNote, contestTitle = ''): string {
  const what =
    ban.scope === 'site'
      ? 'Your account is banned'
      : ban.scope === 'contests'
        ? "You can't take part in contests"
        : ban.scope === 'contest'
          ? `You can't take part in ${contestTitle}`
          : "You can't play battles";
  return `${what} until ${ban.until === null ? `${ban.scope === 'contest' ? 'the organiser' : 'an admin'} lifts the ban` : formatDateTime(ban.until)}.`;
}

/** Reads the `ban` object of an error body or a contest, or null. */
export function parseBan(v: unknown): BanNote | null {
  if (typeof v !== 'object' || v === null) return null;
  const { scope, until } = v as Record<string, unknown>;
  return typeof scope === 'string' ? { scope, until: typeof until === 'number' ? until : null } : null;
}
