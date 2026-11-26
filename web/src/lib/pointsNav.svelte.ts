/**
 * Whether the Points link shows in a student's navigation (v2.2.0, stage J3).
 *
 * The server has one switch for contest points and /api/me does not carry
 * it, so the shell asks the student's own points route, GET /api/points/me,
 * once per sign-in. A 200 means points are on; a 404 (switch off), any other
 * answer or a failed request means no link. This file is in the first load
 * on purpose and imports nothing from routes/points/, so scripts/size-budget.mjs
 * can tell the two apart.
 */
import { getJSON } from './api';

class PointsNav {
  /** True once the probe has seen points switched on. */
  on = $state(false);
}

/** Reactive state read by the shell. */
export const pointsNav = new PointsNav();

let seq = 0;

/** Asks the server whether points are on; call it when a student's session starts. */
export async function probePoints(): Promise<void> {
  const mine = ++seq;
  const on = await getJSON('/api/points/me').then(
    () => true,
    () => false,
  );
  if (mine === seq) pointsNav.on = on;
}

/** Forgets the answer (sign out, or a role that has no points). */
export function forgetPoints(): void {
  seq++;
  pointsNav.on = false;
}
