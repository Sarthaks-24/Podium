// The running battle of battles.spec.ts (v2.2.0, stage J3), layered on the
// in-memory BattlesServer of mocks/battles.ts: the same shared object serves
// several students, and installPlay() adds the routes of a running room on
// top of install(): the room with its problems, the problem workspace, Run,
// Submit, the submission read, Give up, End, the results, and the
// `battle_room` event with the whole table. Playwright runs the route
// registered last first, so these answer before install()'s and fall back to
// it for everything else. Nothing here is the real server: a Submit whose
// code contains WRONG gets Wrong answer on test 3, CE gets a compile error,
// anything else is accepted, each after one poll.
import type { Page, Route } from '@playwright/test';
import { BattlesServer, install } from './battles';

type Json = Record<string, unknown>;

export const CODE = 'K7Q2';
const PENALTY_MS = 5 * 60_000;

interface Cell {
  solved: boolean;
  solveMs: number;
  wrong: number;
  pending: boolean;
}

interface Sub {
  id: number;
  user: number;
  position: number;
  kind: 'submit' | 'run';
  language: string;
  source: string;
  input?: string;
  createdAt: number;
  polls: number;
}

const json = (route: Route, status: number, body?: unknown) =>
  route.fulfill({ status, contentType: 'application/json; charset=utf-8', body: body === undefined ? '' : JSON.stringify(body) });
const fail = (route: Route, status: number, code: string, message: string) => json(route, status, { error: { code, message } });

export class PlayRoom {
  ended = false;
  endedBy = '';
  finalised = false;
  rated = true;
  unratedReason = '';
  /** Unix ms; the room ends by the timer when the clock passes it. */
  endsAt: number;
  gaveUp = new Set<number>();
  private cells = new Map<string, Cell>();
  private subs: Sub[] = [];
  private version = 1;
  private seen = new Map<number, number>();
  /** Every Run, Submit, Give up and End a page sent, in order. */
  log: string[] = [];

  /** The room must be running: create it, join the others and start it first. */
  constructor(
    readonly server: BattlesServer,
    readonly problems = 3,
    minutes = 30,
  ) {
    const room = server.room(CODE);
    if (!room || room.state !== 'running') throw new Error('start room K7Q2 first');
    this.endsAt = (room.startedAt ?? Date.now()) + minutes * 60_000;
  }

  private get room() {
    const r = this.server.room(CODE);
    if (!r) throw new Error('no room');
    return r;
  }

  private cell(user: number, position: number): Cell {
    const key = `${user}:${position}`;
    let c = this.cells.get(key);
    if (!c) this.cells.set(key, (c = { solved: false, solveMs: 0, wrong: 0, pending: false }));
    return c;
  }

  /** A change in the room: every page gets a fresh `battle_room` event. */
  touch(): void {
    this.version++;
  }

  /** The sweep: the timer ended the room. */
  private sweep(): void {
    // The real sweep runs every 10 s; this one lags the end by 3 s so the page is seen saying the time is up.
    if (!this.ended && Date.now() >= this.endsAt + 3000) this.end('timer');
  }

  end(by: string): void {
    this.ended = true;
    this.endedBy = by;
    this.touch();
  }

  /** What the server does after the end: ratings are written. */
  finalise(): void {
    this.finalised = true;
  }

  solve(user: number, position: number, ms: number, wrong = 0): void {
    Object.assign(this.cell(user, position), { solved: true, solveMs: ms, wrong, pending: false });
    this.touch();
  }

  miss(user: number, position: number, wrong = 1): void {
    this.cell(user, position).wrong = wrong;
    this.touch();
  }

  giveUp(user: number): void {
    this.gaveUp.add(user);
    this.touch();
  }

  private solvedCount(user: number): number {
    return Array.from({ length: this.problems }, (_, i) => this.cell(user, i + 1)).filter((c) => c.solved).length;
  }

  private members() {
    return this.room.members;
  }

  view(user: number): Json {
    const room = this.room;
    const base = this.server.view(room, user) as Json;
    const me = this.members().find((m) => m.user === user);
    return {
      ...base,
      state: this.ended ? 'ended' : 'running',
      ends_at: this.endsAt,
      players: this.members().map((m) => ({
        name: this.server.user(m.user).battleName,
        host: m.host,
        me: m.user === user,
        left: m.left,
        gave_up: this.gaveUp.has(m.user),
        finished: this.gaveUp.has(m.user) || this.solvedCount(m.user) === this.problems,
        solved: this.solvedCount(m.user),
      })),
      problems: Array.from({ length: this.problems }, (_, i) => ({ position: i + 1, title: `Problem ${i + 1} title` })),
      you: { host: me?.host === true, player: me !== undefined, left: me?.left === true, gave_up: this.gaveUp.has(user) },
    };
  }

  table(): Json[] {
    return this.members().map((m) => ({
      name: this.server.user(m.user).battleName,
      left: m.left,
      gave_up: this.gaveUp.has(m.user),
      problems: Array.from({ length: this.problems }, (_, i) => {
        const c = this.cell(m.user, i + 1);
        return { position: i + 1, solved: c.solved, ...(c.solved ? { solve_ms: c.solveMs } : {}), wrong: c.wrong, pending: c.pending };
      }),
    }));
  }

  /** The `battle_room` event for a page, once per change; like the server, the end sends one last snapshot. */
  event(user: number): string {
    this.sweep();
    if (this.seen.get(user) === this.version) return '';
    this.seen.set(user, this.version);
    return `event: battle_room\ndata: ${JSON.stringify({ room: this.view(user), table: this.table() })}\n\n`;
  }

  results(user: number): Json {
    const rows = this.members()
      .map((m) => {
        const solves = Array.from({ length: this.problems }, (_, i) => ({ p: i + 1, c: this.cell(m.user, i + 1) })).filter((x) => x.c.solved);
        const wrong = solves.reduce((n, x) => n + x.c.wrong, 0);
        const ms = solves.reduce((n, x) => n + x.c.solveMs + x.c.wrong * PENALTY_MS, 0);
        return { m, solves, wrong, ms };
      })
      .sort((a, b) => b.solves.length - a.solves.length || a.ms - b.ms);
    const rated = this.rated && this.finalised;
    return {
      id: this.room.id,
      code: CODE,
      minutes: this.room.minutes,
      problem_count: this.problems,
      started_at: this.room.startedAt,
      ended_at: Date.now(),
      ended_by: this.endedBy,
      finalised: this.finalised,
      rated: this.rated,
      ...(this.unratedReason ? { unrated_reason: this.unratedReason } : {}),
      players: rows.map((r, i) => ({
        name: this.server.user(r.m.user).battleName,
        me: r.m.user === user,
        place: i + 1,
        solved: r.solves.length,
        seconds: Math.round(r.ms / 1000),
        wrong: r.wrong,
        penalty_seconds: (r.wrong * PENALTY_MS) / 1000,
        solves: r.solves.map((x) => ({ position: x.p, seconds: Math.round(x.c.solveMs / 1000) })),
        judge_error: false,
        left: r.m.left,
        gave_up: this.gaveUp.has(r.m.user),
        ...(rated ? { before: 1200, after: 1200 + (i === 0 ? 16 : -16), change: i === 0 ? 16 : -16 } : {}),
      })),
    };
  }

  private workspace(user: number, position: number): Json {
    return {
      problem_id: 100 + position,
      title: `Problem ${position} title`,
      statement_md: `Add the two numbers of problem ${position}.\n\nInput: two integers.\n\nOutput: their sum.`,
      time_limit_ms: 1000,
      memory_limit_mb: 256,
      languages: [
        { id: 'cpp17', name: 'C++17', time_factor: 1 },
        { id: 'python3', name: 'Python 3', time_factor: 3 },
      ],
      samples: [{ idx: 1, input: '1 2\n', output: '3\n' }],
      starters: {},
      mode: 'whole',
      locked_top: {},
      locked_bottom: {},
      locked_code: 'shown',
      draft: null,
      submissions: this.subs.filter((s) => s.user === user && s.position === position && s.kind === 'submit').reverse().map((s) => this.submissionView(s, false)),
      server_now: Date.now(),
    };
  }

  /** A BattleSubmission; `advance` counts a read, and the second read is judged. */
  submissionView(s: Sub, advance = true): Json {
    if (advance) s.polls++;
    const done = s.polls >= 2 || !advance;
    const base = { id: s.id, position: s.position, kind: s.kind, language: s.language, source: s.source, created_at: s.createdAt, server_now: Date.now() };
    if (!done) return { ...base, state: s.polls === 1 ? 'running' : 'queued', verdict: '', solved: false, failing_test: null, judged_at: null };
    if (s.kind === 'run') {
      const results = [{ label: 'Example 1', verdict: 'AC', time_ms: 12, output: '3\n', expected: '3\n' }];
      if (s.input !== undefined) results[0] = { label: 'Your input', verdict: 'OK', time_ms: 9, output: '7\n', expected: null as unknown as string };
      return { ...base, state: 'done', verdict: 'done', solved: false, failing_test: null, judged_at: Date.now(), results };
    }
    const verdict = s.source.includes('CE') ? 'CE' : s.source.includes('WRONG') ? 'WA' : 'AC';
    return { ...base, state: 'done', verdict, solved: verdict === 'AC', failing_test: verdict === 'WA' ? 3 : null, judged_at: Date.now(), ...(verdict === 'CE' ? { compile_output: 'main.cpp:1:1: error: expected unqualified-id' } : {}) };
  }

  /** A Submit counts when its verdict is read: the cell changes then. */
  private judged(s: Sub): void {
    if (s.kind !== 'submit' || s.polls < 2) return;
    const c = this.cell(s.user, s.position);
    if (!c.pending) return;
    c.pending = false;
    if (s.source.includes('WRONG') || s.source.includes('CE')) c.wrong++;
    else {
      c.solved = true;
      c.solveMs = Date.now() - (this.room.startedAt ?? Date.now());
    }
    this.touch();
  }

  async handle(route: Route, user: number): Promise<void> {
    const req = route.request();
    const url = new URL(req.url());
    const path = url.pathname;
    const method = req.method();
    const body = (req.postDataJSON?.() ?? {}) as Json;
    this.sweep();

    if (path === '/api/events') {
      const own = this.event(user);
      return route.fulfill({ status: 200, headers: { 'Content-Type': 'text/event-stream' }, body: own + `event: clock\ndata: ${JSON.stringify({ server_now: Date.now() })}\n\n` });
    }
    const results = /^\/api\/battles\/battles\/(\d+)$/.exec(path);
    if (results) {
      if (!this.ended || Number(results[1]) !== this.room.id) return fail(route, 404, 'not_found', 'There is no such battle.');
      return json(route, 200, this.results(user));
    }
    const sub = /^\/api\/battles\/submissions\/(\d+)$/.exec(path);
    if (sub) {
      const s = this.subs.find((x) => x.id === Number(sub[1]) && x.user === user);
      if (!s) return fail(route, 404, 'not_found', 'There is no such submission.');
      const view = this.submissionView(s);
      this.judged(s);
      return json(route, 200, view);
    }
    const m = /^\/api\/battles\/rooms\/([A-Za-z0-9]+)(?:\/(give-up|end)|\/problems\/(\d+)(?:\/(submit|run|draft))?)?$/.exec(path);
    if (!m || m[1].toUpperCase() !== CODE) return route.fallback();
    const [, , action, pos, what] = m;
    if (this.ended) return fail(route, 404, 'not_found', 'No room has that code.');
    if (!path.includes('/problems/') && !action && method === 'GET') return json(route, 200, this.view(user));
    if (action === 'give-up') {
      this.log.push(`give-up ${user}`);
      this.giveUp(user);
      return json(route, 200, this.view(user));
    }
    if (action === 'end') {
      this.log.push(`end ${user}`);
      this.rated = false;
      this.unratedReason = 'host_ended';
      this.end('host');
      return json(route, 200, { ...this.view(user), state: 'ended' });
    }
    if (pos) {
      const position = Number(pos);
      if (position < 1 || position > this.problems) return fail(route, 404, 'not_found', 'There is no such problem in this battle.');
      if (!what && method === 'GET') return json(route, 200, this.workspace(user, position));
      if (what === 'draft') return route.fulfill({ status: 204 });
      if (this.gaveUp.has(user)) return fail(route, 409, 'gave_up', 'You gave up this battle.');
      if (this.ended || Date.now() >= this.endsAt) return fail(route, 409, 'time_up', 'The time is up.');
      const s: Sub = {
        id: this.subs.length + 1,
        user,
        position,
        kind: what === 'run' ? 'run' : 'submit',
        language: String(body.language ?? 'cpp17'),
        source: String(body.source ?? ''),
        input: typeof body.input === 'string' ? body.input : undefined,
        createdAt: Date.now(),
        polls: 0,
      };
      this.subs.push(s);
      this.log.push(`${s.kind} ${user} ${position}`);
      if (s.kind === 'submit') {
        this.cell(user, position).pending = true;
        this.touch();
      }
      return json(route, 201, this.submissionView(s, false) && { ...this.submissionView(s, false), state: 'queued', verdict: '', solved: false, failing_test: null, judged_at: null });
    }
    return route.fallback();
  }
}

/** Makes the page act as student `userId` in the running room. */
export async function installPlay(page: Page, server: BattlesServer, play: PlayRoom, userId: number): Promise<void> {
  await install(page, server, userId);
  await page.route(
    (url) => url.pathname.startsWith('/api/battles/') || url.pathname === '/api/events',
    (route) => play.handle(route, userId),
  );
}
