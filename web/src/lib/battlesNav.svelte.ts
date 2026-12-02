/**
 * Whether the Battles link shows in the navigation (every role) (v2.2.0, stage J2).
 *
 * The server has one switch for battles and /api/me does not carry it, so
 * the shell asks the cheapest battles route, GET /api/battles/topics, once
 * per sign-in. A 200 means battles are on; a 404 (switch off), any other
 * answer or a failed request means no link. This file is in the first load
 * on purpose and imports nothing from routes/battles/, so scripts/size-budget.mjs
 * can tell the two apart.
 */
import { getJSON } from './api';

class BattlesNav {
  /** True once the probe has seen battles switched on. */
  on = $state(false);
}

/** Reactive state read by the shell. */
export const battlesNav = new BattlesNav();

let seq = 0;

/** Asks the server whether battles are on; call it when a student's session starts. */
export async function probeBattles(): Promise<void> {
  const mine = ++seq;
  const on = await getJSON('/api/battles/topics').then(
    () => true,
    () => false,
  );
  if (mine === seq) battlesNav.on = on;
}

/** Forgets the answer (sign out, or a role that has no battles). */
export function forgetBattles(): void {
  seq++;
  battlesNav.on = false;
}
