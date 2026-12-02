import { isAIDraft } from './ai';
import type { ProblemSummary } from './problems';

/** Whether a validated AI draft can be accepted without review. */
export function canAcceptWithoutReview(problem: Pick<ProblemSummary, 'tags' | 'validated'> & { accepted?: boolean }): boolean {
  return problem.validated && isAIDraft(problem.tags) && !problem.accepted;
}

/** Plain-language explanations for each refusal from problem acceptance. */
export const ACCEPT_REFUSAL_TEXT: Record<string, string> = {
  not_found: 'Problem not found.',
  deleted: 'Problem was deleted.',
  being_checked: 'Problem is being checked.',
  not_validated: 'Problem has not passed validation.',
  not_ai: 'Problem is not an AI draft.',
  already_accepted: 'Problem is already accepted without review.',
};
