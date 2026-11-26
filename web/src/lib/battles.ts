/**
 * Battle settings of a bank problem, for organiser screens only (the student
 * first load must not pull this in). The topic list mirrors
 * server/internal/battles/topics.go; battles.test.ts fails when the two differ.
 * Organisers read it from here because GET /api/battles/topics is a student
 * route that answers 404 while battles are off.
 */
import { sendJSON } from './api';

export interface BattleTopic {
  id: string;
  name: string;
}

/** The fixed topic list, in display order. */
export const BATTLE_TOPICS: readonly BattleTopic[] = [
  { id: 'arrays', name: 'Arrays' },
  { id: 'strings', name: 'Strings' },
  { id: 'math', name: 'Math' },
  { id: 'greedy', name: 'Greedy' },
  { id: 'sorting', name: 'Sorting' },
  { id: 'binary-search', name: 'Binary search' },
  { id: 'two-pointers', name: 'Two pointers' },
  { id: 'hashing', name: 'Hashing' },
  { id: 'stacks-queues', name: 'Stacks and queues' },
  { id: 'recursion', name: 'Recursion' },
  { id: 'graphs', name: 'Graphs' },
  { id: 'trees', name: 'Trees' },
  { id: 'dynamic-programming', name: 'Dynamic programming' },
  { id: 'bit-manipulation', name: 'Bit manipulation' },
];

/** GET /api/admin/problems/battle-pool: eligible problems per topic. */
export interface BattlePool {
  eligible: number;
  topics: { id: string; name: string; easy: number; medium: number; hard: number; unset: number; total: number }[];
}

/** The display name of a topic id; the id itself when it is not on the list. */
export function topicName(id: string): string {
  return BATTLE_TOPICS.find((t) => t.id === id)?.name ?? id;
}

/** Topic names for a table cell, in list order: "Arrays, Math". */
export function topicList(ids: readonly string[] | undefined): string {
  const have = new Set(ids ?? []);
  return BATTLE_TOPICS.filter((t) => have.has(t.id)).map((t) => t.name).join(', ');
}

/** PUT /api/admin/problems/{id}/battle. */
export function saveBattle(id: number, allowed: boolean, topics: string[]) {
  return sendJSON<{ id: number; battle_allowed: boolean; battle_topics: string[] }>('PUT', `/api/admin/problems/${id}/battle`, { allowed, topics });
}

/** What the add-problems note says for `battle_note`; "" shows none. */
export function battleNoteText(note: string | undefined): string {
  if (note === 'running') return 'This problem is in a running battle. Students in that battle have seen it.';
  if (note === 'recent') return 'This problem was used in a battle in the last 30 days.';
  return '';
}
