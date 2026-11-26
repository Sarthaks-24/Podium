// The contest points routes of docs/API.md "Contest points" for
// points.spec.ts and the screen audit (v2.2.0, stage J3), in memory. One
// student is signed in. `on` false answers 404 to every points route;
// `board` null answers 404 to the leaderboard (hidden by an admin).
import type { Page, Route } from '@playwright/test';
import { longLivedEvents } from '../sse';

export interface Award {
  contest_id: number;
  title: string;
  place: number;
  field: number;
  points: number;
  at: number;
  removed: boolean;
  note?: string;
}

export interface Row {
  place: number;
  name: string;
  points: number;
  contests: number;
  me?: boolean;
}

export interface PointsOptions {
  on?: boolean;
  awards?: Award[];
  adjustments?: { delta: number; at: number; note: string }[];
  total?: number;
  contests?: number;
  board?: { rows: Row[]; me: { place: number; points: number; contests: number } } | null;
}

const DAY = 86_400_000;
const NOW = Date.now();

/** A history with every row type: two awards, one removed, one adjustment. */
export const FULL: PointsOptions = {
  total: 116,
  contests: 2,
  awards: [
    { contest_id: 4, title: 'Week 6', place: 3, field: 20, points: 91, at: NOW - 2 * DAY, removed: false },
    { contest_id: 3, title: 'Week 5', place: 1, field: 18, points: 100, at: NOW - 9 * DAY, removed: true, note: 'Removed after integrity review' },
    { contest_id: 2, title: 'Week 4', place: 18, field: 20, points: 15, at: NOW - 16 * DAY, removed: false },
  ],
  adjustments: [{ delta: 10, at: NOW - 5 * DAY, note: 'Adjusted by staff' }],
  board: {
    rows: [
      { place: 1, name: 'Riya Shah', points: 212, contests: 3 },
      { place: 2, name: 'Kabir Rao', points: 140, contests: 2 },
      { place: 3, name: 'Student 2', points: 116, contests: 2, me: true },
    ],
    me: { place: 3, points: 116, contests: 2 },
  },
};

export const EMPTY: PointsOptions = { total: 0, contests: 0, awards: [], adjustments: [], board: null };

export const HIDDEN_SELF: PointsOptions = {
  ...FULL,
  board: { rows: FULL.board!.rows.slice(0, 2), me: { place: 0, points: 116, contests: 2 } },
};

const json = (route: Route, status: number, body: unknown) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });

/** Installs the routes for one signed-in student. */
export async function install(page: Page, options: PointsOptions = {}): Promise<{ log: string[] }> {
  const o = { on: true, ...FULL, ...options };
  const log: string[] = [];
  await longLivedEvents(page);
  await page.route(
    (url) => url.pathname.startsWith('/api/'),
    async (route) => {
      const path = new URL(route.request().url()).pathname;
      log.push(path);
      const missing = () => json(route, 404, { error: { code: 'not_found', message: 'This API route does not exist.' } });
      if (path === '/api/me') return json(route, 200, { id: 2, email: 'student2@college.edu', name: 'Student 2', avatar_url: '', role: 'student', theme: '', verdicts: 'standard', editor_colours: 'night', theme_custom: null, leaderboards_hidden: o.board?.me.place === 0, keep_mode: 'nobody', remembered: false });
      if (path === '/api/auth/config') return json(route, 200, { mode: 'production', contact_email: 'priya@college.edu' });
      if (path === '/api/events') return route.fulfill({ status: 200, headers: { 'Content-Type': 'text/event-stream' }, body: `event: clock\ndata: ${JSON.stringify({ server_now: Date.now() })}\n\n` });
      if (path === '/api/me/profile') return json(route, 200, { member_since: NOW - 30 * DAY, last_sign_in: NOW - 3_600_000 });
      if (path === '/api/me/contests') return json(route, 200, { contests: [] });
      if (path === '/api/battles/topics') return missing();
      if (path === '/api/points/me') return o.on ? json(route, 200, { total: o.total, contests: o.contests, awards: o.awards, adjustments: o.adjustments }) : missing();
      if (path === '/api/points/leaderboard') return o.on && o.board ? json(route, 200, { shown: true, ...o.board }) : missing();
      return missing();
    },
  );
  return { log };
}
