// k6 load test for podium battles: run it at the same time as contest.js
// against the same server, to see whether a room of players slows an exam.
//
// BATTLE_STUDENTS testing-mode students (made by seed.py --battle-students)
// play in rooms of ROOM_SIZE. setup() switches battles on through the owner
// API and has each room's host create it; the others join with its code,
// and after everyone has joined the host's player starts it.
// Every player then presses Run on the samples and, a few seconds later,
// Submit with the same code, once every SUBMIT_EVERY_S seconds, until the
// battle ends. The programs are wrong or do not compile until the last
// SOLVE_LAST_S seconds, when every player sends a correct one, so a room
// does not end early because everyone solved the problem: battle jobs keep
// arriving for the whole length of the run.
//
// See README.md in this folder for how to run it and read the results.

import http from 'k6/http';
import { check } from 'k6';
import exec from 'k6/execution';
import { setTimeout } from 'k6/timers';
import { Counter, Trend } from 'k6/metrics';

function num(v, def) {
  const n = Number(v);
  return v === undefined || v === '' || Number.isNaN(n) ? def : n;
}

const BASE = (__ENV.BASE_URL || 'http://127.0.0.1:8080').replace(/\/$/, '');
const ORIGIN = __ENV.ORIGIN || 'http://localhost:5173';
const BATTLE_STUDENTS = num(__ENV.BATTLE_STUDENTS, 75);
const ROOM_SIZE = num(__ENV.ROOM_SIZE, 15);
const MINUTES = num(__ENV.MINUTES, 15);
const SUBMIT_EVERY_S = num(__ENV.SUBMIT_EVERY_S, 20);
const SOLVE_LAST_S = num(__ENV.SOLVE_LAST_S, 60);
const JOIN_WAIT_S = num(__ENV.JOIN_WAIT_S, 20);
const RESULTS = __ENV.RESULTS || 'results';

export const options = {
  scenarios: {
    players: {
      executor: 'per-vu-iterations',
      exec: 'player',
      vus: BATTLE_STUDENTS,
      iterations: 1,
      maxDuration: `${Math.ceil(MINUTES + 4)}m`,
      gracefulStop: '30s',
    },
  },
  thresholds: Object.assign({
    'http_req_duration{kind:api}': ['p(95)<300'],
    'http_req_failed{kind:api}': ['rate<0.01'],
  }, Object.fromEntries(['signin', 'room', 'join', 'start', 'run', 'submit', 'draft', 'verdict']
    .map((n) => [`http_req_duration{name:${n}}`, ['max>=0']]))),
  setupTimeout: '120s',
  summaryTrendStats: ['avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max', 'count'],
};

// 409 (a Submit still waiting, a room not yet started) and 429 (a limit) are
// the rules working and are counted on their own.
http.setResponseCallback(http.expectedStatuses({ min: 200, max: 399 }, 409, 429));

const refused = new Counter('battle_refused');
const apiErrors = new Counter('api_errors');
const submitsAccepted = new Counter('battle_submits_accepted');
const runsAccepted = new Counter('battle_runs_accepted');
const verdicts = new Counter('battle_verdicts');
// Seconds from pressing Submit to a verdict, seen by polling every 2 s.
const verdictSeconds = new Trend('battle_verdict_s');

const P = '../../problems/';
const CORRECT = open(P + 'a-plus-b/solution.cpp');
// Wrong on the first hidden test, or not a program at all.
const WRONG = [
  '#include <cstdio>\nint main(){puts("0");}\n',
  '#include <cstdio>\nint main( { return 0 }\n',
  open(P + 'a-plus-b/brute.py'),
];

const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function params(name, extra) {
  return Object.assign({ tags: { kind: 'api', name }, responseType: 'text', headers: { 'Content-Type': 'application/json', Origin: ORIGIN } }, extra || {});
}

async function call(method, path, body, name, extra) {
  const res = await http.asyncRequest(method, BASE + path, body === null ? null : JSON.stringify(body), params(name, extra));
  if (res.status === 409 || res.status === 429) refused.add(1, { name, status: String(res.status) });
  else if (res.status >= 400) apiErrors.add(1, { name, status: String(res.status) });
  return res;
}

function email(n) {
  return `battle${String(n).padStart(4, '0')}@load.test`;
}

export function setup() {
  const json = { headers: { 'Content-Type': 'application/json', Origin: ORIGIN }, responseType: 'text', tags: { kind: 'setup' } };
  const si = http.post(`${BASE}/api/auth/test-signin`, JSON.stringify({ email: 'owner@podium.test', name: 'Load owner', role: 'owner', next: '/' }), json);
  if (si.status !== 200) throw new Error(`owner sign-in failed: ${si.status}; is ${BASE} a testing-mode server?`);
  const on = http.put(`${BASE}/api/admin/battles/settings`, JSON.stringify({ on: true, players_max: ROOM_SIZE, during_contest: true }), json);
  if (on.status !== 200) throw new Error(`switch battles on: ${on.status} ${on.body}`);
  const pool = http.get(`${BASE}/api/admin/problems/battle-pool`, json);
  if (pool.status !== 200 || pool.json('eligible') < 1) throw new Error(`no eligible battle problem (${pool.status} ${pool.body}); run seed.py --battle-students ${BATTLE_STUDENTS} first`);
  http.cookieJar().clear(BASE);

  // Each room's host makes it here, in a session of their own, so every
  // player knows the code. The host's VU signs in again and starts it.
  const rooms = Math.ceil(BATTLE_STUDENTS / ROOM_SIZE);
  const codes = [];
  for (let r = 0; r < rooms; r++) {
    const jar = new http.CookieJar();
    const host = Object.assign({}, json, { jar });
    const login = http.post(`${BASE}/api/auth/test-signin`, JSON.stringify({ email: email(r * ROOM_SIZE + 1), name: `Battle student ${r * ROOM_SIZE + 1}`, role: 'student', next: '/' }), host);
    if (login.status !== 200) throw new Error(`host sign-in: ${login.status} ${login.body}`);
    const made = http.post(`${BASE}/api/battles/rooms`, JSON.stringify({ topics: ['arrays'], difficulty: 'easy', problems: 1, minutes: MINUTES, rated: false }), host);
    if (made.status !== 201) throw new Error(`create room ${r + 1}: ${made.status} ${made.body}`);
    codes.push(made.json('code'));
  }
  // Start happens JOIN_WAIT_S after the players arrive (which takes up to 5 s).
  const end = Date.now() + (JOIN_WAIT_S + 5) * 1000 + MINUTES * 60000;
  console.log(JSON.stringify({ event: 'battles', students: BATTLE_STUDENTS, rooms, room_size: ROOM_SIZE, codes, ends_at: end }));
  return { codes, end };
}

export async function player(data) {
  const n = exec.scenario.iterationInTest + 1;
  const room = Math.floor((n - 1) / ROOM_SIZE);
  const host = (n - 1) % ROOM_SIZE === 0;
  const path = `/api/battles/rooms/${data.codes[room]}`;
  await pause(Math.random() * 5000);
  const si = await call('POST', '/api/auth/test-signin', { email: email(n), name: `Battle student ${n}`, role: 'student', next: '/' }, 'signin');
  check(si, { 'signed in': (r) => r.status === 200 });
  if (si.status !== 200) return;
  if (host) {
    await pause(JOIN_WAIT_S * 1000);
    const started = await call('POST', `${path}/start`, null, 'start');
    if (started.status !== 200) return;
  } else {
    const joined = await call('POST', `${path}/join`, null, 'join');
    if (joined.status !== 200) return;
    for (let i = 0; i < 60; i++) {
      const r = await call('GET', path, null, 'room');
      if (r.status === 200 && r.json('state') === 'running') break;
      await pause(2000);
    }
  }
  await play(path, n, data);
}

async function play(path, n, data) {
  const who = `battle${n}`;
  let count = 0;
  const stopAt = data.end - 3000;
  while (Date.now() < stopAt) {
    await pause(SUBMIT_EVERY_S * 1000 * (0.5 + Math.random()));
    const last = Date.now() > data.end - SOLVE_LAST_S * 1000;
    const src = last ? CORRECT : WRONG[count % WRONG.length];
    const body = { language: src === WRONG[2] ? 'python3' : 'cpp17', source: `${src}\n// ${who} ${count++}\n` };
    const run = await call('POST', `${path}/problems/1/run`, body, 'run');
    if (run.status === 201) runsAccepted.add(1);
    await pause(3000);
    const t0 = Date.now();
    const sub = await call('POST', `${path}/problems/1/submit`, body, 'submit');
    if (sub.status !== 201) continue;
    submitsAccepted.add(1);
    const id = sub.json('id');
    for (let i = 0; i < 60; i++) {
      await pause(2000);
      const v = await call('GET', `/api/battles/submissions/${id}`, null, 'verdict');
      if (v.status === 200 && v.json('state') !== 'queued' && v.json('state') !== 'running') {
        verdicts.add(1, { verdict: v.json('verdict') });
        verdictSeconds.add((Date.now() - t0) / 1000);
        break;
      }
    }
    await call('PUT', `${path}/problems/1/draft`, body, 'draft');
  }
}

export function handleSummary(data) {
  return { [`${RESULTS}/battles-summary.json`]: JSON.stringify(data, null, 2) };
}
