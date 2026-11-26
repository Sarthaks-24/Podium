/**
 * How a waiting room hears about changes. Stage H replaces the body of
 * watchRoom with the `battle_room` event (SSE); the screens only call
 * watchRoom, so they stay as they are. Until then it asks the server for the
 * room every ROOM_POLL_MS, the first time at once.
 */
import { ApiError } from '../../lib/api';
import { getRoom, type Room } from './api';

export const ROOM_POLL_MS = 3000;

export interface RoomWatcher {
  /** Each answer, the first one included. */
  room(room: Room): void;
  /** A failed read. A 401, 403 or 404 ends the watching; anything else is tried again. */
  error(e: unknown): void;
}

/** Starts watching a room; returns the function that stops it. */
export function watchRoom(code: string, watcher: RoomWatcher, read: (code: string) => Promise<Room> = getRoom): () => void {
  let stopped = false;
  let timer: ReturnType<typeof setTimeout> | undefined;
  const tick = async () => {
    try {
      const room = await read(code);
      if (stopped) return;
      watcher.room(room);
    } catch (e) {
      if (stopped) return;
      watcher.error(e);
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) return;
    }
    timer = setTimeout(() => void tick(), ROOM_POLL_MS);
  };
  void tick();
  return () => {
    stopped = true;
    clearTimeout(timer);
  };
}
