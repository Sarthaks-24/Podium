// The admin battle and points routes of docs/API.md for admin-ratings.spec.ts
// and the screen audit (v2.2.0, stage K), laid over the Dashboard mock of
// screens.ts (a route added later wins). State is in memory and every
// change is logged, so a test can check what was sent.
import type { Page, Route } from '@playwright/test';
import { mockApi, type Who } from './screens';

const json = (route: Route, status: number, body: unknown) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
const NOW = Date.now();
const HOUR = 3_600_000;

export interface Student {
  user_id: number;
  name: string;
  email: string;
  battle_name: string;
  rating: number;
  battles: number;
  streak: number;
  best_streak: number;
  last_battle: number;
  blocked: boolean;
  points: number;
  contests: number;
  points_activity: number;
}

export function students(many = 0): Student[] {
  const base: Student[] = [
    { user_id: 7, name: 'Asha Rao', email: 'asha@college.edu', battle_name: 'Fast Fox', rating: 1284, battles: 6, streak: 2, best_streak: 3, last_battle: NOW - 2 * HOUR, blocked: false, points: 212, contests: 3, points_activity: NOW - 30 * HOUR },
    { user_id: 8, name: 'Kabir Rao', email: 'kabir@college.edu', battle_name: 'Night Owl', rating: 1200, battles: 0, streak: 0, best_streak: 0, last_battle: 0, blocked: true, points: 0, contests: 0, points_activity: 0 },
    { user_id: 9, name: 'Meera Iyer', email: 'meera@college.edu', battle_name: '', rating: 1200, battles: 0, streak: 0, best_streak: 0, last_battle: 0, blocked: false, points: 140, contests: 2, points_activity: NOW - 90 * HOUR },
  ];
  for (let i = 0; i < many; i++) {
    base.push({ user_id: 100 + i, name: `Student ${String(i).padStart(3, '0')}`, email: `s${i}@college.edu`, battle_name: `Player${i}`, rating: 1200, battles: 0, streak: 0, best_streak: 0, last_battle: 0, blocked: false, points: 0, contests: 0, points_activity: 0 });
  }
  return base;
}

export interface RatingsOptions {
  who: Who;
  many?: number;
  pointsOn?: boolean;
  battlesOn?: boolean;
}

export async function install(page: Page, options: RatingsOptions) {
  await mockApi(page, options.who);
  const state = {
    students: students(options.many),
    battles: { on: options.battlesOn ?? true, players_max: 15, during_contest: true, leaderboard_shown: false },
    points: { points_on: options.pointsOn ?? true, leaderboard_shown: false },
    running: true,
    calls: [] as { method: string; path: string; body: unknown }[],
  };
  const room = (i: number) => ({
    id: i,
    code: i === 2 ? 'K7QZ' : 'M4TN',
    state: i === 2 ? (state.running ? 'running' : 'ended') : 'ended',
    host: i === 2 ? 'Asha Rao' : 'Kabir Rao',
    host_battle_name: i === 2 ? 'Fast Fox' : 'Night Owl',
    players: i === 2 ? 3 : 2,
    minutes: 30,
    created_at: NOW - (i === 2 ? 1 : 50) * HOUR,
    started_at: NOW - (i === 2 ? 1 : 50) * HOUR,
    ended_at: i === 2 && state.running ? null : NOW - 49 * HOUR,
    ...(i === 2 && state.running ? {} : { ended_by: i === 2 ? 'admin' : 'timer' }),
    finalised: i !== 2,
    rated: i !== 2,
    ...(i === 2 && !state.running ? { unrated_reason: 'admin_ended' } : {}),
  });
  const denied = options.who === 'admin';
  await page.route(
    (url) => url.pathname.startsWith('/api/admin/battles') || url.pathname.startsWith('/api/admin/points'),
    async (route) => {
      const req = route.request();
      const path = new URL(req.url()).pathname;
      const method = req.method();
      const body = method === 'GET' || method === 'DELETE' || !req.postData() ? null : req.postDataJSON();
      if (method !== 'GET') state.calls.push({ method, path, body });
      if (denied && method === 'PUT' && (path.endsWith('/settings') || path.includes('/ratings/') || /\/points\/\d+$/.test(path))) {
        return json(route, 403, { error: { code: 'forbidden', message: 'This is for owners only.' } });
      }
      if (path === '/api/admin/battles/settings') {
        if (method === 'PUT') Object.assign(state.battles, body);
        return json(route, 200, state.battles);
      }
      if (path === '/api/admin/points/settings') {
        if (method === 'PUT') Object.assign(state.points, body);
        return json(route, 200, state.points);
      }
      if (path === '/api/admin/battles/leaderboard') {
        state.battles.leaderboard_shown = (body as { shown: boolean }).shown;
        return json(route, 200, { shown: state.battles.leaderboard_shown });
      }
      if (path === '/api/admin/points/leaderboard') {
        state.points.leaderboard_shown = (body as { shown: boolean }).shown;
        return json(route, 200, { shown: state.points.leaderboard_shown });
      }
      if (path === '/api/admin/battles/players') {
        return json(route, 200, {
          players: state.students.map((s) => ({ user_id: s.user_id, name: s.name, email: s.email, battle_name: s.battle_name, rating: s.rating, battles: s.battles, streak: s.streak, best_streak: s.best_streak, last_battle: s.last_battle, blocked: s.blocked })),
        });
      }
      if (path === '/api/admin/points/players') {
        if (!state.points.points_on) return json(route, 404, { error: { code: 'not_found', message: 'This API route does not exist.' } });
        return json(route, 200, { players: state.students.map((s) => ({ user_id: s.user_id, name: s.name, email: s.email, total: s.points, contests: s.contests, hidden: false, last_activity: s.points_activity })) });
      }
      let m = /^\/api\/admin\/battles\/blocks\/(\d+)$/.exec(path);
      if (m) {
        const s = state.students.find((x) => x.user_id === Number(m![1]))!;
        s.blocked = method === 'PUT';
        return json(route, 200, { blocked: s.blocked });
      }
      m = /^\/api\/admin\/battles\/names\/(\d+)\/reset$/.exec(path);
      if (m) {
        const s = state.students.find((x) => x.user_id === Number(m![1]))!;
        s.battle_name = s.name.split(' ')[0];
        return json(route, 200, { name: s.battle_name });
      }
      m = /^\/api\/admin\/battles\/ratings\/(\d+)$/.exec(path);
      if (m) {
        const rating = (body as { rating: number }).rating;
        state.students.find((x) => x.user_id === Number(m![1]))!.rating = rating;
        return json(route, 200, { rating });
      }
      m = /^\/api\/admin\/points\/(\d+)$/.exec(path);
      if (m) {
        const s = state.students.find((x) => x.user_id === Number(m![1]))!;
        const before = s.points;
        s.points = (body as { total: number }).total;
        return json(route, 200, { user_id: s.user_id, before, total: s.points });
      }
      if (path === '/api/admin/battles' && method === 'GET') return json(route, 200, { total: 2, page: 1, per: 25, rows: [room(2), room(1)] });
      m = /^\/api\/admin\/battles\/(\d+)\/end$/.exec(path);
      if (m && method === 'POST') {
        state.running = false;
        return json(route, 200, room(2));
      }
      m = /^\/api\/admin\/battles\/(\d+)$/.exec(path);
      if (m && method === 'GET') {
        return json(route, 200, {
          id: 1,
          code: 'M4TN',
          minutes: 30,
          problem_count: 3,
          started_at: NOW - 50 * HOUR,
          ended_at: NOW - 49 * HOUR,
          ended_by: 'timer',
          finalised: true,
          rated: true,
          players: [
            { name: 'Asha Rao', battle_name: 'Fast Fox', user_id: 7, me: false, place: 1, solved: 3, seconds: 1260, wrong: 1, penalty_seconds: 300, solves: [], judge_error: false, left: false, gave_up: false, before: 1250, after: 1284, change: 34 },
            { name: 'Kabir Rao', battle_name: 'Night Owl', user_id: 8, me: false, place: 2, solved: 1, seconds: 900, wrong: 0, penalty_seconds: 0, solves: [], judge_error: false, left: false, gave_up: true, before: 1234, after: 1200, change: -34 },
          ],
        });
      }
      return json(route, 404, { error: { code: 'not_found', message: 'This API route does not exist.' } });
    },
  );
  return state;
}
