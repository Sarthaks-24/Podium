// The admin bans routes of docs/API.md for bans.spec.ts and the screen audit
// (v2.2.5, stage F), laid over the Dashboard mock of screens.ts. State is in
// memory and every change is logged, so a test can check what was sent.
import type { Page, Route } from '@playwright/test';
import { mockApi, type Who } from './screens';

const json = (route: Route, status: number, body: unknown) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
const NOW = Date.now();
const DAY = 86_400_000;

export interface BanRow {
  id: number;
  user_id: number;
  email: string;
  scope: string;
  contest_id: number | null;
  reason: string;
  by_user: number | null;
  at: number;
  until: number | null;
  lifted_at: number | null;
  lifted_by: number | null;
  lift_reason: string;
}

const known = new Set(['asha@college.edu', 'kabir@college.edu', 'meera@college.edu']);

export async function install(page: Page, options: { who: Who }) {
  await mockApi(page, options.who);
  const state = {
    bans: [
      { id: 2, user_id: 8, email: 'kabir@college.edu', scope: 'battles', contest_id: null, reason: 'Spamming waiting rooms', by_user: 1, at: NOW - 3 * DAY, until: null, lifted_at: null, lifted_by: null, lift_reason: '' },
      { id: 1, user_id: 9, email: 'meera@college.edu', scope: 'contest', contest_id: 4, reason: 'Copied code in the round', by_user: 1, at: NOW - 10 * DAY, until: null, lifted_at: NOW - 9 * DAY, lifted_by: 1, lift_reason: 'Appeal accepted' },
    ] as BanRow[],
    calls: [] as { method: string; path: string; body: unknown }[],
  };
  await page.route(
    (url) => url.pathname.startsWith('/api/admin/bans') || url.pathname === '/api/admin/contests',
    async (route) => {
      const req = route.request();
      const url = new URL(req.url());
      const method = req.method();
      const body = method === 'GET' || !req.postData() ? null : req.postDataJSON();
      if (url.pathname === '/api/admin/contests') {
        return json(route, 200, { contests: [{ id: 4, slug: 'week-7', title: 'Week 7 contest' }], server_now: NOW });
      }
      if (method !== 'GET') state.calls.push({ method, path: url.pathname, body });
      if (url.pathname === '/api/admin/bans' && method === 'GET') {
        const scope = url.searchParams.get('scope');
        const active = url.searchParams.get('active') === '1';
        return json(route, 200, { bans: state.bans.filter((b) => (!scope || b.scope === scope) && (!active || b.lifted_at === null)) });
      }
      if (url.pathname === '/api/admin/bans' && method === 'POST') {
        const b = body as { email: string; scope: string; contest_id?: number; until?: number; reason: string };
        if (!known.has(b.email)) return json(route, 404, { error: { code: 'no_account', message: 'There is no account for that email address.' } });
        if (state.bans.some((x) => x.email === b.email && x.scope === b.scope && x.lifted_at === null)) {
          return json(route, 409, { error: { code: 'already_banned', message: 'That person already has a ban of this kind.' } });
        }
        const row: BanRow = {
          id: state.bans.length + 1,
          user_id: 7,
          email: b.email,
          scope: b.scope,
          contest_id: b.contest_id ?? null,
          reason: b.reason,
          by_user: 1,
          at: NOW,
          until: b.until ?? null,
          lifted_at: null,
          lifted_by: null,
          lift_reason: '',
        };
        state.bans.unshift(row);
        return json(route, 201, row);
      }
      const m = /^\/api\/admin\/bans\/(\d+)\/lift$/.exec(url.pathname);
      if (m && method === 'POST') {
        const row = state.bans.find((x) => x.id === Number(m[1]));
        if (!row) return json(route, 404, { error: { code: 'not_found', message: 'There is no such ban.' } });
        if (row.lifted_at !== null) return json(route, 409, { error: { code: 'not_active', message: 'This ban is already lifted or has ended.' } });
        row.lifted_at = NOW;
        row.lift_reason = (body as { reason: string }).reason;
        return route.fulfill({ status: 204 });
      }
      return json(route, 404, { error: { code: 'not_found', message: 'This API route does not exist.' } });
    },
  );
  return state;
}
