/**
 * How the battle screen reads the server's judging answers (docs/API.md
 * "Battle judging"). The shared workspace speaks the practice shape; this
 * maps a BattleSubmission to it. A Submit carries only a verdict and the
 * number of the first failing test, so the mapped Submission has no
 * subtasks and no samples; a Run carries its examples and the player's own
 * input. Both are read from GET /api/battles/submissions/{id}, and the
 * server sends no live event for them, so the wire asks for polling.
 */
import type { JudgeWire, Run, RunResult, Submission } from '../../lib/workspace';

/** The shape of docs/API.md `BattleSubmission`. */
export interface BattleSubmission {
  id: number;
  position: number;
  kind: 'submit' | 'run';
  language: string;
  source?: string;
  state: 'queued' | 'running' | 'done' | 'error';
  verdict: string;
  solved: boolean;
  failing_test: number | null;
  created_at: number;
  judged_at: number | null;
  compile_output?: string;
  results?: { label: string; verdict: string; time_ms: number; output: string; expected: string | null; message?: string }[];
  server_now?: number;
}

export function battleSubmission(raw: unknown): Submission {
  const b = raw as BattleSubmission;
  const failed = b.verdict === 'judge_error';
  return {
    id: b.id,
    problem_id: 0,
    language: b.language as Submission['language'],
    state: failed ? 'error' : b.state,
    verdict: failed ? '' : b.verdict,
    score: 0,
    max_score: 0,
    max_time_ms: 0,
    max_memory_kb: 0,
    created_at: b.created_at,
    judged_at: b.judged_at,
    queue_position: null,
    compile_output: b.compile_output ?? '',
    subtasks: [],
    samples: [],
    server_now: b.server_now,
    battle: { failing_test: b.failing_test },
  };
}

export function battleRun(raw: unknown): Run {
  const b = raw as BattleSubmission;
  const results: RunResult[] = (b.results ?? []).map((r) => ({
    kind: r.label === 'Your input' ? 'custom' : 'sample',
    label: r.label,
    verdict: r.verdict,
    time_ms: r.time_ms,
    memory_kb: 0,
    output: r.output,
    expected: r.expected,
    message: r.message,
  }));
  return { id: b.id, state: b.state, compile_output: b.compile_output ?? '', queue_position: null, results, server_now: b.server_now };
}

export const BATTLE_WIRE: JudgeWire = {
  submission: battleSubmission,
  run: battleRun,
  submissionPath: (id) => `/api/battles/submissions/${id}`,
  runPath: (id) => `/api/battles/submissions/${id}`,
  watch: true,
};
