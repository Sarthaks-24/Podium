// Fixtures and the API mock of problems.spec.ts, moved here so a11y.spec.ts
// and baseline.spec.ts reuse them. The spec's header describes them.
import { expect, test, type FileChooser, type Page, type Route } from '@playwright/test';

export function shots(): string {
  return `${test.info().project.testDir}/../../cache/screenshots-m2/`;
}
export const WIDTHS = [375, 768, 1024, 1440] as const;
export const THEMES = ['light', 'dark'] as const;

export const ADMIN = {
  id: 2,
  email: 'arjun.mehta@college.edu',
  name: 'Arjun Mehta',
  avatar_url: '',
  role: 'organiser',
  theme: '',
  verdicts: 'standard',
};
export const STUDENT = { ...ADMIN, id: 7, email: 'asha@college.edu', name: 'Asha Rao', role: 'student' };

export const T0 = 1792183192359;

export type Json = Record<string, unknown>;

// Node's Buffer, which file choosers need; the tsconfig leaves Node's types
// out so the app code cannot reach for them.
export const NodeBuffer = (globalThis as unknown as { Buffer: { from(text: string): Uint8Array } }).Buffer;

/**
 * Starts collecting file choosers before the page loads. Subscribing turns on
 * Chromium's file chooser interception asynchronously, so subscribing just
 * before the click can lose the race under load.
 */
export function watchFileChoosers(page: Page) {
  const seen: FileChooser[] = [];
  page.on('filechooser', (chooser) => seen.push(chooser));
  return {
    async next(): Promise<FileChooser> {
      await expect.poll(() => seen.length, { message: 'no file chooser opened' }).toBeGreaterThan(0);
      return seen.shift()!;
    },
  };
}

/** A .zip "file" for a file chooser; the mock reads its bytes back as text. */
export function zipFile(name: string, text: string) {
  return { name, mimeType: 'application/zip', buffer: NodeBuffer.from(text) };
}

export function test_(idx: number, group: number | 'sample' | null, input: string, output: string): Json {
  return {
    idx,
    sample: group === 'sample',
    subtask_idx: typeof group === 'number' ? group : null,
    input_size: input.length,
    output_size: output.length,
    input_preview: input.slice(0, 200),
    output_preview: output.slice(0, 200),
  };
}

export const LONG_INPUT = `200000\n${Array.from({ length: 60 }, (_, i) => (i * 7919) % 1000000).join(' ')}\n`;

export function problemFixtures(): Record<number, Json> {
  const base = {
    difficulty: '',
    tags: [],
    origin: 'import',
    archived: false,
    validated: false,
    validated_at: null,
    validated_hash: null,
    checker: 'tokens',
    epsilon: 1e-6,
    checker_source: '',
    brute: null,
    validator: null,
    problems: [],
    warnings: [],
  };
  return {
    1: {
      ...base,
      id: 1,
      slug: 'a-plus-b',
      title: 'A plus B',
      difficulty: 'easy',
      tags: ['math', 'intro'],
      test_count: 5,
      points: 100,
      validated: true,
      validated_at: T0 - 86400000,
      updated_at: T0 - 86400000,
      statement_md:
        'Given two integers $a$ and $b$ with $|a|, |b| \\le 10^9$, print $a + b$.\n\n' +
        '## Input\n\nOne line with $a$ and $b$, separated by a space.\n\n' +
        '## Output\n\nPrint the sum:\n\n$$\nS = a + b\n$$\n\n' +
        'Use `long long` in C++, because $2 \\cdot 10^9$ does not fit in `int`.',
      time_limit_ms: 1000,
      memory_limit_mb: 256,
      reference: { language: 'cpp17', source: '#include <iostream>\nint main() {\n    long long a, b;\n    std::cin >> a >> b;\n    std::cout << a + b << "\\n";\n}\n' },
      brute: { language: 'python3', source: 'a, b = map(int, input().split())\nprint(a + b)\n' },
      samples: [1, 2],
      subtasks: [
        { idx: 1, points: 40, title: 'Small numbers', tests: '3-4' },
        { idx: 2, points: 60, title: 'Full range', tests: '5' },
      ],
      tests: [
        test_(1, 'sample', '1 2\n', '3\n'),
        test_(2, 'sample', '-5 7\n', '2\n'),
        test_(3, 1, '10 20\n', '30\n'),
        test_(4, 1, '0 0\n', '0\n'),
        test_(5, 2, '1000000000 1000000000\n', '2000000000\n'),
      ],
      starters: {},
      mode: 'whole',
      locked_top: {},
      locked_bottom: {},
      content_hash: 'h1',
    },
    2: {
      ...base,
      id: 2,
      slug: 'interval-covering',
      title: 'Interval covering',
      difficulty: 'medium',
      tags: ['greedy'],
      origin: 'manual',
      test_count: 7,
      points: 100,
      updated_at: T0 - 3600000,
      statement_md: 'Cover the segment $[0, L]$ with the fewest intervals.',
      time_limit_ms: 2000,
      memory_limit_mb: 256,
      checker: 'float',
      reference: { language: 'java21', source: 'class Main { public static void main(String[] a) {} }\n' },
      validator: { language: 'python3', source: 'import sys\n' },
      samples: [1],
      subtasks: [
        { idx: 1, points: 30, title: 'n up to 1000', tests: '2-4' },
        { idx: 2, points: 70, title: '', tests: '5-6' },
      ],
      tests: [
        test_(1, 'sample', '3 10\n0 4\n3 8\n7 10\n', '3\n'),
        test_(2, 1, '1 5\n0 5\n', '1\n'),
        test_(3, 1, '2 5\n0 3\n2 5\n', '2\n'),
        test_(4, 1, '2 5\n0 2\n3 5\n', '-1\n'),
        test_(5, 2, LONG_INPUT, '17\n'),
        test_(6, 2, LONG_INPUT, '18\n'),
        test_(7, null, LONG_INPUT, '19\n'),
      ],
      problems: ['Test 7 is in no subtask. Add it to a subtask, or mark it as a sample.'],
      warnings: ['No brute force: validation cannot check the reference against a second solution.'],
      content_hash: 'h2',
    },
    3: {
      ...base,
      id: 3,
      slug: 'old-sorting',
      title: 'Old sorting',
      archived: true,
      test_count: 3,
      points: 100,
      updated_at: T0 - 30 * 86400000,
      statement_md: 'Sort the numbers.',
      time_limit_ms: 1000,
      memory_limit_mb: 256,
      reference: { language: 'python3', source: 'print()\n' },
      samples: [],
      subtasks: [],
      tests: [],
      content_hash: 'h3',
    },
    4: {
      ...base,
      id: 4,
      slug: 'average-speed',
      title: 'Average speed',
      test_count: 15,
      points: 100,
      updated_at: T0 - 7200000,
      statement_md: 'Print the average speed with an absolute or relative error of at most $10^{-6}$.',
      time_limit_ms: 1000,
      memory_limit_mb: 256,
      checker: 'float',
      reference: { language: 'java21', source: 'class Main {}\n' },
      brute: { language: 'python3', source: 'print(2.5\n' },
      samples: [1, 7],
      subtasks: [{ idx: 1, points: 100, title: 'All', tests: '2-6, 8-15' }],
      tests: Array.from({ length: 15 }, (_, i) => test_(i + 1, i === 0 || i === 6 ? 'sample' : 1, '2\n10 4\n', '2.500000\n')),
      content_hash: 'h4',
    },
    5: {
      ...base,
      id: 5,
      slug: 'pair-sums',
      title: 'Pair sums',
      test_count: 5,
      points: 100,
      updated_at: T0 - 600000,
      statement_md: 'Count pairs with sum $k$.',
      time_limit_ms: 1000,
      memory_limit_mb: 256,
      reference: { language: 'cpp17', source: 'int main() {}\n' },
      samples: [1],
      subtasks: [{ idx: 1, points: 100, title: 'All', tests: '2-5' }],
      tests: [
        test_(1, 'sample', '3 4\n1 2 3\n', '1\n'),
        test_(2, 1, '2 3\n1 2\n', '1\n'),
        test_(3, 1, '2 9\n1 2\n', '0\n'),
        { ...test_(4, 1, '5 6\n1 2 3 4 5\n', ''), output_missing: true },
        { ...test_(5, 1, '1 1\n1\n', ''), output_missing: true },
      ],
      problems: ['Tests 4-5 have no expected output yet. Validate makes them from the reference solution.'],
      content_hash: 'h5',
    },
  };
}

export function summary(over: Json = {}): Json {
  return {
    reference_passed: 5,
    reference_total: 5,
    brute_agreed: 5,
    brute_total: 5,
    validator_passed: 0,
    validator_total: 0,
    max_time_ms: 212,
    time_limit_ms: 1000,
    problems: [],
    warnings: ['There is no validator.'],
    ...over,
  };
}

export function validationOf(state: string, hash: string, over: Json = {}): Json {
  return {
    id: 1,
    state,
    content_hash: hash,
    current: true,
    queued_at: T0 - 60000,
    finished_at: state === 'queued' || state === 'running' ? null : T0,
    queue_position: null,
    compile: [],
    tests: [],
    summary: null,
    error: null,
    ...over,
  };
}

export function passedFor(hash: string): Json {
  return validationOf('passed', hash, {
    tests: [1, 2, 3, 4, 5].flatMap((idx) => [
      { idx, role: 'reference', verdict: 'AC', time_ms: 10 + idx * 40, memory_kb: 3200, message: '' },
      { idx, role: 'brute', verdict: 'AC', time_ms: 30, memory_kb: 9100, message: '' },
    ]),
    summary: summary(),
  });
}

export const FAILED_4 = validationOf('failed', 'h4', {
  compile: [
    { role: 'reference', verdict: 'OK', output: '' },
    { role: 'brute', verdict: 'CE', output: '  File "brute.py", line 1\n    print(2.5\n         ^\nSyntaxError: \'(\' was never closed' },
  ],
  tests: Array.from({ length: 15 }, (_, i) =>
    i === 6
      ? { idx: 7, role: 'reference', verdict: 'WA', time_ms: 31, memory_kb: 24576, message: 'Line 1: expected 2.500000, found 2.400000 (error 0.04 > 1e-06)' }
      : { idx: i + 1, role: 'reference', verdict: 'AC', time_ms: 20 + i * 3, memory_kb: 24576, message: '' },
  ),
  summary: summary({
    reference_passed: 14,
    reference_total: 15,
    brute_agreed: 0,
    brute_total: 0,
    max_time_ms: 62,
    problems: ['The brute force did not compile, so nothing was compared.'],
    warnings: ['There is no validator.'],
  }),
});

export function json(route: Route, status: number, body?: unknown) {
  return route.fulfill({
    status,
    contentType: 'application/json; charset=utf-8',
    body: body === undefined ? '' : JSON.stringify(body),
  });
}

export function apiError(route: Route, status: number, code: string, message: string, extra: Json = {}) {
  return json(route, status, { error: { code, message, ...extra } });
}

export function summaryOf(p: Json): Json {
  const keys = ['id', 'slug', 'title', 'difficulty', 'tags', 'origin', 'archived', 'test_count', 'points', 'validated', 'validated_at', 'updated_at'];
  return { ...Object.fromEntries(keys.map((k) => [k, p[k]])), accepted: p.accepted ?? false, battle_allowed: p.battle_allowed ?? false, battle_topics: p.battle_topics ?? [] };
}

/** Installs the API mock for one page and returns its mutable state. */
/** Problem 1's revisions (contract C4), newest first: 3 edited the statement, 2 the tests. */
export function revisionsFixture(): Json {
  return {
    revision: { id: 14, rev: 3 },
    revisions_total: 3,
    revisions: [
      { id: 14, rev: 3, created_at: T0 - 3_600_000, created_by: { user_id: 2, email: 'arjun.mehta@college.edu', name: 'Arjun Mehta' }, reason: 'Fix the bound on n in the statement.', content_hash: 'h1', statement_changed: true, judging_changed: false, reconstructed: false, validated: true, pinned_in: [] },
      { id: 12, rev: 2, created_at: T0 - 86_400_000, created_by: { user_id: 2, email: 'arjun.mehta@college.edu', name: 'Arjun Mehta' }, reason: '', content_hash: 'h0', statement_changed: false, judging_changed: true, reconstructed: false, validated: true, pinned_in: [{ contest_id: 4, slug: 'week-6', label: 'A' }] },
      { id: 11, rev: 1, created_at: T0 - 2 * 86_400_000, created_by: null, reason: '', content_hash: 'hx', statement_changed: false, judging_changed: false, reconstructed: false, validated: false, pinned_in: [] },
    ],
    live_contests: [],
  };
}

export async function mockApi(page: Page, who: 'organiser' | 'student' = 'organiser') {
  const state = {
    problems: problemFixtures(),
    validations: { 1: passedFor('h1'), 4: structuredClone(FAILED_4) } as Record<number, Json>,
    // What later GETs of .../validation answer, one entry per poll.
    scripts: {} as Record<number, Json[]>,
    puts: [] as Json[],
    archived: [] as number[],
    // Bodies of POST ./restore, and whether the original slug is now used by another problem.
    restores: [] as Json[],
    restoreTaken: false,
    imports: [] as string[],
    // The query string of each import (on_conflict, slug, file_name), "" when none, and whether the colliding problem is in a running contest.
    importQueries: [] as string[],
    importLive: false,
    generates: [] as Json[],
    generations: {} as Record<number, Json>,
    genScripts: {} as Record<number, Json[]>,
    // How the next generation ends: 'ok', 'compile' (the reference fails to compile) or 'stale' (the problem changed).
    genOutcome: 'ok' as 'ok' | 'compile' | 'stale',
    nextId: 10,
    hash: 100,
    diffQueries: [] as string[],
    // Contests for Add to contest: a draft, an upcoming one, and one that has ended.
    contests: [
      { id: 7, slug: 'week-7', title: 'Week 7', starts_at: T0 + 7 * 86400000, ends_at: T0 + 7 * 86400000 + 7200000, state: 'upcoming', published: false, problems: [{ problem_id: 2, label: 'A', title: 'Interval covering' }] },
      { id: 8, slug: 'week-8', title: 'Week 8', starts_at: T0 + 14 * 86400000, ends_at: T0 + 14 * 86400000 + 7200000, state: 'upcoming', published: true, problems: [] },
      { id: 6, slug: 'week-6', title: 'Week 6', starts_at: T0 - 7 * 86400000, ends_at: T0 - 7 * 86400000 + 7200000, state: 'ended', published: true, problems: [] },
    ] as Json[],
    contestPuts: [] as { id: number; body: Json[] }[],
    /** Bodies of POST .../problems/add, with the contest they went to. */
    contestAdds: [] as { id: number; body: Json }[],
    /** Bodies of PUT .../battle, with the problem they went to. */
    battlePuts: [] as { id: number; body: Json }[],
    /** What the next add answers in battle_note: "running", "recent" or "". */
    battleNote: '',
  };
  Object.assign(state.problems[1], revisionsFixture());

  await page.route(
    (url) => url.pathname.startsWith('/api/'),
    async (route) => {
      const req = route.request();
      const url = new URL(req.url());
      const path = url.pathname;
      const method = req.method();
      const me = who === 'organiser' ? ADMIN : STUDENT;

      if (path === '/api/me' && method === 'GET') return json(route, 200, me);
      if (path.startsWith('/api/admin/') && me.role === 'student') {
        return apiError(route, 403, 'forbidden', 'You do not have access to this. Ask an admin or an owner if you need it.');
      }

      const add = path.match(/^\/api\/admin\/contests\/(\d+)\/problems\/add$/);
      if (add && method === 'POST') {
        const c = state.contests.find((x) => x.id === Number(add[1]));
        if (!c) return apiError(route, 404, 'not_found', 'There is no contest with that id.');
        const body = req.postDataJSON() as { problem_ids: number[] };
        state.contestAdds.push({ id: c.id as number, body });
        const have = c.problems as Json[];
        const added: Json[] = [];
        const refused: Json[] = [];
        for (const pid of body.problem_ids) {
          if (have.some((x) => x.problem_id === pid)) {
            refused.push({ problem_id: pid, reason: 'already_added' });
            continue;
          }
          const label = String.fromCharCode(65 + have.length);
          have.push({ problem_id: pid, label, title: String(state.problems[pid]?.title ?? '') });
          added.push({ problem_id: pid, label });
        }
        return json(route, 200, { added, refused, battle_note: state.battleNote });
      }
      if (path === '/api/admin/problems/battle-pool' && method === 'GET') {
        const ids = ['arrays', 'strings', 'math'];
        const names: Record<string, string> = { arrays: 'Arrays', strings: 'Strings', math: 'Math' };
        const eligible = Object.values(state.problems).filter((p) => p.battle_allowed && p.validated && !p.archived);
        const topics = ids.map((id) => {
          const n = eligible.filter((p) => ((p.battle_topics as string[] | undefined) ?? []).includes(id)).length;
          return { id, name: names[id], easy: n, medium: 0, hard: 0, unset: 0, total: n };
        });
        return json(route, 200, { eligible: eligible.length, topics });
      }
      if (path === '/api/admin/problems' && method === 'GET') {
        const all = Object.values(state.problems);
        const list = url.searchParams.get('archived') === '1' ? all : all.filter((p) => !p.archived);
        return json(route, 200, { problems: list.map(summaryOf) });
      }
      if (path === '/api/admin/contests' && method === 'GET') return json(route, 200, { contests: state.contests });
      const cm = path.match(/^\/api\/admin\/contests\/(\d+)(\/problems)?$/);
      if (cm) {
        const c = state.contests.find((x) => x.id === Number(cm[1]));
        if (!c) return apiError(route, 404, 'not_found', 'There is no contest with that id.');
        if (!cm[2] && method === 'GET') return json(route, 200, c);
        if (cm[2] && method === 'PUT') {
          const body = req.postDataJSON() as Json[];
          state.contestPuts.push({ id: c.id as number, body });
          c.problems = body.map((x) => ({ ...x, title: String(state.problems[Number(x.problem_id)]?.title ?? '') }));
          return json(route, 200, c);
        }
      }
      if (path === '/api/admin/problems' && method === 'POST') {
        const body = req.postDataJSON() as { title: string; slug?: string };
        if (String(body.title ?? '').trim() === '') {
          // Go: problemError answers FieldErrors with 400 and its own sentence (problems/http.go).
          return apiError(route, 400, 'bad_request', 'Some fields need fixing.', { fields: { title: 'Enter a title.' } });
        }
        // The server makes the slug from the title, with a number when it is taken.
        const base = body.title.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
        let slug = base;
        for (let n = 2; Object.values(state.problems).some((p) => p.slug === slug); n++) slug = `${base}-${n}`;
        const id = state.nextId++;
        const p = {
          ...problemFixtures()[3],
          id,
          title: body.title,
          slug,
          archived: false,
          origin: 'manual',
          statement_md: '',
          test_count: 0,
          points: 0,
          updated_at: T0,
          reference: { language: 'cpp17', source: '#include <bits/stdc++.h>\nint main() {}\n' },
          content_hash: 'new',
        };
        state.problems[id] = p;
        return json(route, 201, p);
      }
      if (path === '/api/admin/problems/import' && method === 'POST') {
        const type = (await req.headerValue('content-type')) ?? '';
        if (type !== 'application/zip') return apiError(route, 415, 'bad_request', 'Send the pack as application/zip.');
        const text = req.postDataBuffer()?.toString('utf8') ?? '';
        state.imports.push(text);
        state.importQueries.push(url.search);
        const choice = url.searchParams.get('on_conflict');
        if (text === 'dupe pack' && !choice) {
          const week = { contest_id: 2, slug: 'week-6', title: 'Week 6 practice', label: 'A' };
          return apiError(route, 409, 'conflict', 'A problem with the slug a-plus-b already exists. Choose what to do with this pack.', {
            suggested_slug: 'a-plus-b-2',
            existing: {
              id: 1, title: 'A plus B', slug: 'a-plus-b',
              live_contests: state.importLive ? [week] : [], hidden_live_contests: 0,
              open_contests: state.importLive ? [] : [week], hidden_open_contests: 1,
            },
          });
        }
        if (text === 'dupe pack' && choice) {
          if (choice === 'replace') return json(route, 201, state.problems[1]);
          if (choice === 'archive_existing') state.problems[1].archived = true;
          const id = state.nextId++;
          const slug = choice === 'rename' ? (url.searchParams.get('slug') ?? '') : 'a-plus-b';
          const p = { ...problemFixtures()[1], id, title: 'A plus B again', slug, validated: false, validated_at: null, content_hash: 'imp' };
          state.problems[id] = p;
          return json(route, 201, p);
        }
        if (text.startsWith('bad')) {
          return apiError(route, 400, 'bad_request', 'The pack has 2 problems. Fix them and import it again.', {
            problems: ['problem.yaml: unknown key "timelimit". Did you mean time_limit_ms?', 'tests/03.out is missing.'],
          });
        }
        const id = state.nextId++;
        // "good pack 2" makes "Pair with sum 2", so several packs in one pick have different names (C1-025).
        const n = text.match(/^good pack (\d+)$/)?.[1];
        const title = n ? `Pair with sum ${n}` : 'Pair with sum';
        const p = { ...problemFixtures()[1], id, title, slug: n ? `pair-with-sum-${n}` : 'pair-with-sum', validated: false, validated_at: null, content_hash: 'imp' };
        state.problems[id] = p;
        return json(route, 201, p);
      }

      const m = path.match(/^\/api\/admin\/problems\/(\d+)(\/.*)?$/);
      if (m) {
        const id = Number(m[1]);
        const rest = m[2] ?? '';
        const p = state.problems[id];
        if (!p) return apiError(route, 404, 'not_found', 'There is no problem with that id.');

        if (rest === '' && method === 'GET') return json(route, 200, p);
        if (rest === '/battle' && method === 'PUT') {
          const body = req.postDataJSON() as { allowed: boolean; topics: string[] };
          state.battlePuts.push({ id, body });
          if (body.allowed && body.topics.length === 0) {
            const why = 'Choose at least one topic before allowing the problem in battles.';
            return apiError(route, 400, 'bad_request', why, { fields: { topics: why } });
          }
          p.battle_allowed = body.allowed;
          p.battle_topics = [...new Set(body.topics)];
          return json(route, 200, { id, battle_allowed: p.battle_allowed, battle_topics: p.battle_topics });
        }
        if (rest === '/revisions/diff' && method === 'GET') {
          state.diffQueries.push(url.search);
          const to = Number(url.searchParams.get('to'));
          return json(route, 200, {
            from_rev: to - 1, to_rev: to, title_from: 'A plus B', title_to: 'A plus B',
            changed: to === 3 ? ['statement'] : ['tests'], statement_only: to === 3, coarse: false,
            lines: to === 3 ? [{ op: 'same', text: 'Read two integers.' }, { op: 'del', text: '1 <= n <= 10' }, { op: 'add', text: '1 <= n <= 100' }] : [{ op: 'same', text: 'Read two integers.' }],
          });
        }
        if (rest === '' && method === 'PUT') {
          const body = req.postDataJSON() as Json;
          state.puts.push(body);
          if (((p.live_contests as unknown[] | undefined) ?? []).length > 0 && String(body.reason ?? '').trim() === '') {
            return apiError(route, 400, 'bad_request', 'Say why you changed the problem while a contest is live.', {
              fields: { reason: 'Say why you changed the problem while a contest is live.' },
            });
          }
          if (body.time_limit_ms === 99999) {
            return apiError(route, 400, 'bad_request', 'Some fields need fixing.', {
              fields: { time_limit_ms: 'Set a time limit from 100 to 10000 ms.', 'subtasks[1].points': 'Points run from 1 to 1000.' },
            });
          }
          const subtasks: Json[] = (body.subtasks as Json[]).map((s, i) => ({ ...s, idx: i + 1 }));
          // As hash.go: only judged fields change the content hash, so a statement or title edit keeps the validation.
          const judged = (x: Json) =>
            JSON.stringify([x.time_limit_ms, x.memory_limit_mb, x.checker, x.checker === 'float' ? x.epsilon : 0, x.checker === 'custom' ? x.checker_source : '',
              x.reference, x.brute ?? null, x.validator ?? null, x.samples, (x.subtasks as Json[]).map((s) => [Number(s.points), String(s.tests).replace(/\s/g, '')])]);
          const same = judged(p) === judged(body);
          const hash = same ? String(p.content_hash) : `h${state.hash++}`;
          const { reason: _reason, ...edit } = body;
          void _reason;
          Object.assign(p, edit, {
            subtasks,
            points: subtasks.reduce((n, s) => n + Number(s.points), 0),
            content_hash: hash,
            validated: same ? p.validated : p.validated_hash === hash,
            updated_at: T0,
          });
          return json(route, 200, p);
        }
        if (rest === '/restore' && method === 'POST') {
          const body = req.postDataJSON() as Json;
          state.restores.push(body);
          if (state.restoreTaken && body.slug === '') {
            return apiError(route, 409, 'conflict', `Another problem now uses ${p.slug}. Choose a new slug.`, {
              fields: { slug: `Another problem now uses ${p.slug}. Choose a new slug.` },
              suggested_slug: `${p.slug}-2`,
            });
          }
          Object.assign(p, { archived: false, slug: body.slug || p.slug });
          return json(route, 200, p);
        }
        if (rest === '' && method === 'DELETE') {
          p.archived = true;
          state.archived.push(id);
          return json(route, 204);
        }
        if (rest === '/validation' && method === 'GET') {
          const script = state.scripts[id];
          if (script && script.length > 0) {
            state.validations[id] = script.shift()!;
            const v = state.validations[id];
            if (v.state === 'passed') Object.assign(p, { validated: true, validated_at: T0, validated_hash: p.content_hash });
          }
          const v = state.validations[id];
          return v ? json(route, 200, { ...v, current: v.content_hash === p.content_hash }) : apiError(route, 404, 'not_found', 'This problem has not been validated yet.');
        }
        if (rest === '/validate' && method === 'POST') {
          if ((p.problems as string[]).length > 0) {
            return apiError(route, 400, 'bad_request', 'This problem cannot be validated yet.', { problems: p.problems });
          }
          const hash = p.content_hash as string;
          state.validations[id] = validationOf('queued', hash, { queue_position: 2 });
          if (id === 4) {
            state.scripts[id] = [validationOf('running', hash), { ...structuredClone(FAILED_4), content_hash: hash }];
          } else {
            state.scripts[id] = [validationOf('queued', hash, { queue_position: 1 }), validationOf('running', hash), passedFor(hash)];
          }
          return json(route, 202, state.validations[id]);
        }
        if (rest === '/generate' && method === 'POST') {
          const body = req.postDataJSON() as Json;
          state.generates.push(body);
          if (id === 4) {
            return json(route, 409, {
              error: { code: 'not_ready', message: 'The problem is not ready. Fix these first.', problems: ['Add a reference solution first.'] },
            });
          }
          if (body.then_validate && (p.problems as string[]).some((line) => !line.includes('no expected output'))) {
            return apiError(route, 409, 'not_ready', 'This problem cannot be validated yet.', {
              problems: (p.problems as string[]).filter((line) => !line.includes('no expected output')),
            });
          }
          const idxs = (p.tests as Json[]).filter((t) => body.all || t.output_missing).map((t) => Number(t.idx));
          const results = idxs.map((idx) => ({ idx, verdict: 'OK', time_ms: 200 + idx * 3 }));
          const done: Json =
            state.genOutcome === 'compile'
              ? { results: [], compile_output: 'main.cpp:3:5: error: expected ; before return\n', summary: { applied: 0, problems: [] } }
              : state.genOutcome === 'stale'
                ? { results, summary: { applied: 0, problems: ['The problem changed while outputs were generated. Generate them again.'] } }
                : { results, summary: { applied: idxs.length, problems: [], ...(body.then_validate ? { validating: true } : {}) } };
          state.generations[id] = { id: 1, state: 'queued', results: [], error: null };
          state.genScripts[id] = [
            { id: 1, state: 'running', results: [], error: null },
            { id: 1, state: 'done', error: null, ...done },
          ];
          return json(route, 202, state.generations[id]);
        }
        if (rest === '/generation' && method === 'GET') {
          const script = state.genScripts[id];
          if (script && script.length > 0) {
            state.generations[id] = script.shift()!;
            if (state.generations[id].state === 'done' && state.genOutcome === 'ok') {
              for (const t of p.tests as Json[]) {
                if (t.output_missing) Object.assign(t, { output_missing: false, output_size: 2, output_preview: '2\n' });
              }
              p.problems = [];
              p.content_hash = `h${state.hash++}`;
              // Then the server queues the validation (generate.go Finish).
              if ((state.generations[id].summary as Json | undefined)?.validating) {
                const hash = p.content_hash as string;
                state.validations[id] = validationOf('queued', hash, { queue_position: 1 });
                state.scripts[id] = [validationOf('running', hash), passedFor(hash)];
              }
            }
          }
          const g = state.generations[id];
          return g ? json(route, 200, g) : apiError(route, 404, 'not_found', 'Outputs were never generated for this problem.');
        }
        if (rest === '/tests' && method === 'PUT') {
          p.tests = [test_(1, 'sample', '1 1\n', '2\n'), test_(2, null, '2 2\n', '4\n')];
          p.test_count = 2;
          return json(route, 200, p);
        }
      }
      return apiError(route, 404, 'not_found', 'This API route does not exist.');
    },
  );
  return state;
}

export interface Screen {
  name: string;
  path: string;
  title: string;
  ready: (page: Page) => Promise<void>;
}

export const SCREENS: Screen[] = [
  {
    name: 'problems-bank',
    path: '/admin/problems',
    title: 'Problems · podium',
    ready: (page) => expect(page.getByRole('link', { name: 'Interval covering', exact: true })).toBeVisible(),
  },
  {
    name: 'problem-editor',
    path: '/admin/problems/1',
    title: 'A plus B · Problems · podium',
    ready: async (page) => {
      await expect(page.getByRole('heading', { level: 1 })).toHaveText('A plus B');
      await expect(page.locator('.statement .katex').first()).toBeVisible();
    },
  },
  {
    name: 'problem-editor-warnings',
    path: '/admin/problems/2',
    title: 'Interval covering · Problems · podium',
    ready: (page) => expect(page.getByRole('group', { name: 'Fix this before you validate' })).toBeVisible(),
  },
  {
    name: 'problem-editor-failed',
    path: '/admin/problems/4',
    title: 'Average speed · Problems · podium',
    ready: (page) => expect(page.locator('.status')).toHaveText('Validation failed on test 7'),
  },
  {
    name: 'problem-editor-missing-outputs',
    path: '/admin/problems/5',
    title: 'Pair sums · Problems · podium',
    ready: (page) => expect(page.locator('.status')).toHaveText('Not validated, 5 tests'),
  },
  {
    name: 'problem-not-found',
    path: '/admin/problems/999',
    title: 'Problem not found · podium',
    ready: (page) => expect(page.getByRole('link', { name: 'Go to Problems.' })).toBeVisible(),
  },
];
