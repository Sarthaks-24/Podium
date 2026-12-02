// The battles server of battles-setup.spec.ts (v2.2.0, stage J2), kept in
// one in-memory object so several pages can act as several students at once:
// install() gives a page one student's view of the same rooms. Fifteen users
// are simulated; the ones a test does not drive with a page act through the
// server's own methods (join, leave, start), which do what the real routes
// do. Answers follow docs/API.md "Battles: rooms". The rating and the
// leaderboard routes (stage G) answer 404 unless `rating` is set.
import type { Page, Route } from '@playwright/test';
import { longLivedEvents } from '../sse';

type Json = Record<string, unknown>;

export const USER_COUNT = 15;
export const POOL = {
  eligible: 10,
  topics: [
    { id: 'arrays', name: 'Arrays', easy: 2, medium: 1, hard: 0, unset: 0, total: 3 },
    { id: 'strings', name: 'Strings', easy: 3, medium: 2, hard: 1, unset: 0, total: 6 },
    { id: 'math', name: 'Math', easy: 1, medium: 2, hard: 0, unset: 1, total: 4 },
    { id: 'graphs', name: 'Graphs', easy: 0, medium: 1, hard: 2, unset: 0, total: 3 },
    { id: 'trees', name: 'Trees', easy: 0, medium: 0, hard: 0, unset: 0, total: 0 },
  ],
};

export interface User {
  id: number;
  email: string;
  name: string;
  battleName: string;
}

/** Fifteen students, ids 1 to 15, with battle names Player 1 and so on. */
export function makeUsers(count = USER_COUNT): User[] {
  return Array.from({ length: count }, (_, i) => ({
    id: i + 1,
    email: `student${i + 1}@college.edu`,
    name: `Student ${i + 1}`,
    battleName: i === 0 ? 'Fast Fox' : `Player ${i + 1}`,
  }));
}

interface Member {
  user: number;
  host: boolean;
  left: boolean;
}

interface Room {
  id: number;
  code: string;
  state: 'waiting' | 'running';
  topics: string[];
  difficulty: string;
  problems: number;
  minutes: number;
  rated: boolean;
  createdAt: number;
  startedAt: number | null;
  members: Member[];
}

export interface Options {
  /** The battles switch; off answers 404 on every student route. */
  on?: boolean;
  playersMax?: number;
  /** A contest is in progress, so Create answers 409. */
  contestRunning?: boolean;
  /** Serves the stage G routes. */
  rating?: boolean;
  /** Student ids an admin has blocked. */
  blocked?: number[];
  /** Student ids who started with the hide-me setting on. */
  hidden?: number[];
  /** Roles other than student, by user id (v2.2.5, stage E). */
  roles?: Record<number, 'organiser' | 'admin' | 'owner'>;
}

const CODES = ['K7Q2', 'M4X9', 'P3H8', 'W6T5', 'B9R2', 'D2F7'];

export class BattlesServer {
  on: boolean;
  playersMax: number;
  contestRunning: boolean;
  rating: boolean;
  blocked: Set<number>;
  hidden: Set<number>;
  users: User[];
  rooms: Room[] = [];
  /** Every write a page made, in order, for assertions. */
  log: { user: number; method: string; path: string; body: unknown }[] = [];
  /** Server-sent events waiting for a page, by student; the page's next stream read takes them. */
  pushed = new Map<number, string[]>();
  private nextId = 1;
  private codes = 0;

  roles: Record<number, string>;

  constructor(options: Options = {}, users = makeUsers()) {
    this.on = options.on ?? true;
    this.playersMax = options.playersMax ?? 15;
    this.contestRunning = options.contestRunning ?? false;
    this.rating = options.rating ?? false;
    this.blocked = new Set(options.blocked ?? []);
    this.hidden = new Set(options.hidden ?? []);
    this.roles = options.roles ?? {};
    this.users = users;
  }

  user(id: number): User {
    return this.users.find((u) => u.id === id) ?? { id, email: `student${id}@college.edu`, name: `Student ${id}`, battleName: `Player ${id}` };
  }

  room(code: string): Room | undefined {
    return this.rooms.find((r) => r.code === code.toUpperCase() && r.state !== undefined);
  }

  private member(room: Room, user: number): Member | undefined {
    return room.members.find((m) => m.user === user);
  }

  /** What GET /api/battles/rooms/{code} answers for one student. */
  view(room: Room, viewer: number): Json {
    const me = this.member(room, viewer);
    return {
      id: room.id,
      code: room.code,
      state: room.state,
      topics: room.topics,
      difficulty: room.difficulty,
      problem_count: room.problems,
      minutes: room.minutes,
      rated: room.rated,
      created_at: room.createdAt,
      started_at: room.startedAt,
      ends_at: room.startedAt === null ? null : room.startedAt + room.minutes * 60_000,
      ended_at: null,
      players_max: this.playersMax,
      players: room.members.map((m) => ({ name: this.user(m.user).battleName, host: m.host, me: m.user === viewer, left: m.left, gave_up: false, finished: false, solved: 0 })),
      problems: room.state === 'running' ? Array.from({ length: room.problems }, (_, i) => ({ position: i + 1, title: `Problem ${i + 1}` })) : [],
      you: { host: me?.host === true, player: me !== undefined, left: me?.left === true, gave_up: false },
      server_now: Date.now(),
    };
  }

  /** A state change reaches every player still in the room, as the real server's does. */
  private notify(room: Room): void {
    for (const m of room.members) if (!m.left) this.push(m.user, room.code);
  }

  /** Sends the student a `battle_room` event: the room as they see it, like the real server's. */
  push(user: number, code: string): void {
    const room = this.room(code);
    if (!room) return;
    const data = JSON.stringify({ room: this.view(room, user), table: [] });
    this.pushed.set(user, [...(this.pushed.get(user) ?? []), `event: battle_room\ndata: ${data}\n\n`]);
  }

  /** The error a route would answer, or null when the request may go on. */
  private refuse(user: number, kind: 'make' | 'read'): { status: number; code: string; message: string } | null {
    if (!this.on) return { status: 404, code: 'not_found', message: 'This API route does not exist.' };
    if (kind === 'make' && this.blocked.has(user)) return { status: 403, code: 'battle_blocked', message: "You can't play battles right now. Ask an admin." };
    return null;
  }

  create(user: number, body: Json): { status: number; body: Json } {
    const no = this.refuse(user, 'make');
    if (no) return { status: no.status, body: { error: no } };
    if (this.contestRunning) return fail(409, 'contest_running', "Battles can't start while a contest is running. Try again after it ends.");
    if (this.rooms.some((r) => r.members.some((m) => m.user === user && m.host && !m.left))) return fail(409, 'has_open_room', 'You already have an open room. Leave it first.');
    const topics = (body.topics as string[]) ?? [];
    if (topics.length === 0) return fail(400, 'bad_request', 'Choose at least one topic.', { topics: 'Choose at least one topic.' });
    const minutes = Number(body.minutes);
    if (!(minutes >= 10 && minutes <= 90)) return fail(400, 'bad_request', 'Minutes must be from 10 to 90.', { minutes: 'Minutes must be from 10 to 90.' });
    const room: Room = {
      id: this.nextId++,
      code: CODES[this.codes++ % CODES.length],
      state: 'waiting',
      topics,
      difficulty: String(body.difficulty ?? 'mixed'),
      problems: Number(body.problems ?? 3),
      minutes,
      rated: body.rated !== false,
      createdAt: Date.now(),
      startedAt: null,
      members: [{ user, host: true, left: false }],
    };
    this.rooms.push(room);
    return { status: 201, body: this.view(room, user) };
  }

  change(user: number, code: string, body: Json): { status: number; body: Json } {
    const room = this.room(code);
    if (!this.on || !room) return fail(404, 'not_found', 'No room has that code.');
    if (!this.member(room, user)?.host) return fail(403, 'not_host', 'Only the host can change the room.');
    if (room.state !== 'waiting') return fail(409, 'not_waiting', 'The battle has started.');
    Object.assign(room, { topics: body.topics, difficulty: body.difficulty, problems: body.problems, minutes: body.minutes, rated: body.rated });
    this.notify(room);
    return { status: 200, body: this.view(room, user) };
  }

  join(user: number, code: string): { status: number; body: Json } {
    const no = this.refuse(user, 'make');
    if (no) return { status: no.status, body: { error: no } };
    const room = this.room(code);
    if (!room) return fail(404, 'not_found', 'No room has that code.');
    const there = this.member(room, user);
    if (there && !there.left) return { status: 200, body: this.view(room, user) };
    if (room.state !== 'waiting' && !there) return fail(409, 'not_waiting', 'This battle has already started.');
    if (room.members.filter((m) => !m.left).length >= this.playersMax) return fail(409, 'room_full', `This room is full. It holds ${this.playersMax} players.`);
    if (there) there.left = false;
    else room.members.push({ user, host: false, left: false });
    this.notify(room);
    return { status: 200, body: this.view(room, user) };
  }

  leave(user: number, code: string): { status: number; body: Json } {
    const room = this.room(code);
    const me = room && this.member(room, user);
    if (!this.on || !room || !me) return fail(404, 'not_found', 'No room has that code.');
    me.left = true;
    this.notify(room);
    return { status: 200, body: this.view(room, user) };
  }

  start(user: number, code: string): { status: number; body: Json } {
    const room = this.room(code);
    if (!this.on || !room) return fail(404, 'not_found', 'No room has that code.');
    if (!this.member(room, user)?.host) return fail(403, 'not_host', 'Only the host can start the battle.');
    if (room.state !== 'waiting') return fail(409, 'not_waiting', 'The battle has already started.');
    room.state = 'running';
    room.startedAt = Date.now();
    this.notify(room);
    return { status: 200, body: this.view(room, user) };
  }

  read(user: number, code: string): { status: number; body: Json } {
    const no = this.refuse(user, 'read');
    if (no) return { status: no.status, body: { error: no } };
    const room = this.room(code);
    if (!room || (room.state === 'running' && !this.member(room, user))) return fail(404, 'not_found', 'No room has that code.');
    return { status: 200, body: this.view(room, user) };
  }
}

function fail(status: number, code: string, message: string, fields?: Record<string, string>): { status: number; body: Json } {
  return { status, body: { error: { code, message, ...(fields ? { fields } : {}) } } };
}

const json = (route: Route, status: number, body?: unknown) =>
  route.fulfill({ status, contentType: 'application/json; charset=utf-8', body: body === undefined ? '' : JSON.stringify(body) });

/** Makes the page act as student `userId` against the shared server. */
export async function install(page: Page, server: BattlesServer, userId: number): Promise<void> {
  await longLivedEvents(page);
  const names = new Map<number, string>();
  await page.route(
    (url) => url.pathname.startsWith('/api/'),
    async (route) => {
      const req = route.request();
      const path = new URL(req.url()).pathname;
      const method = req.method();
      const u = server.user(userId);
      const body = (req.postDataJSON?.() ?? {}) as Json;
      const answer = (r: { status: number; body: Json }) => json(route, r.status, r.body);
      const off = () => json(route, 404, { error: { code: 'not_found', message: 'This API route does not exist.' } });
      if (method !== 'GET') server.log.push({ user: userId, method, path, body });

      if (path === '/api/me') {
        return json(route, 200, { id: u.id, email: u.email, name: u.name, avatar_url: '', role: server.roles[userId] ?? 'student', theme: '', verdicts: 'standard', editor_colours: 'night', theme_custom: null, leaderboards_hidden: server.hidden.has(userId), keep_mode: 'nobody', remembered: false });
      }
      if (path === '/api/auth/config') return json(route, 200, { mode: 'production', contact_email: 'priya@college.edu' });
      if (path === '/api/events') return route.fulfill({ status: 200, headers: { 'Content-Type': 'text/event-stream' }, body: (server.pushed.get(userId)?.splice(0).join('') ?? '') + `event: clock\ndata: ${JSON.stringify({ server_now: Date.now() })}\n\n` });
      if (path === '/api/me/profile') return json(route, 200, { member_since: Date.now() - 86_400_000, last_sign_in: Date.now() - 3_600_000 });
      if (path === '/api/me/contests') return json(route, 200, { contests: [] });
      if (path === '/api/me/leaderboards' && method === 'PUT') {
        if (body.hidden === true) server.hidden.add(userId);
        else server.hidden.delete(userId);
        return json(route, 200, { hidden: body.hidden === true });
      }

      if (!path.startsWith('/api/battles/')) return json(route, 404, { error: { code: 'not_found', message: 'This API route does not exist.' } });
      if (!server.on) return off();
      if (path === '/api/battles/topics') return json(route, 200, { topics: POOL.topics.map((t) => ({ id: t.id, name: t.name })) });
      if (path === '/api/battles/pool') return json(route, 200, POOL);
      if (path === '/api/battles/me/name') {
        if (method === 'GET') return json(route, 200, { name: names.get(userId) ?? u.battleName });
        const name = String(body.name ?? '').trim();
        if (name.length < 3 || name.length > 20) return json(route, 400, { error: { code: 'bad_request', message: 'Use 3 to 20 letters, digits, spaces, _ or -.', fields: { name: 'Use 3 to 20 letters, digits, spaces, _ or -.' } } });
        if (server.users.some((o) => o.id !== userId && o.battleName.toLowerCase() === name.toLowerCase())) return json(route, 409, { error: { code: 'name_taken', message: 'That name is taken. Try another.' } });
        names.set(userId, name);
        u.battleName = name;
        return json(route, 200, { name });
      }
      if (path === '/api/battles/me' && server.rating) return json(route, 200, { rating: 1284, last_change: 18, streak: 3, battles: 21, adjustments: [{ delta: 25, at: Date.now() - 86_400_000, note: 'Adjusted by staff' }] });
      if (path === '/api/battles/leaderboard' && server.rating) {
        return json(route, 200, {
          rows: [
            { place: 1, name: 'Riya', rating: 1410, battles: 34 },
            { place: 2, name: 'Kabir', rating: 1352, battles: 19 },
            { place: 3, name: u.battleName, rating: 1284, battles: 21, me: true },
          ],
        });
      }
      if (path === '/api/battles/me' || path === '/api/battles/leaderboard') return off();

      if (path === '/api/battles/rooms' && method === 'POST') return answer(server.create(userId, body));
      const m = /^\/api\/battles\/rooms\/([A-Za-z0-9]+)(?:\/(join|leave|start))?$/.exec(path);
      if (m) {
        const [, code, action] = m;
        if (action === 'join') return answer(server.join(userId, code));
        if (action === 'leave') return answer(server.leave(userId, code));
        if (action === 'start') return answer(server.start(userId, code));
        if (method === 'PUT') return answer(server.change(userId, code, body));
        if (method === 'GET') return answer(server.read(userId, code));
      }
      return off();
    },
  );
}
