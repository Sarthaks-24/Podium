/**
 * How a waiting room hears about changes: the `battle_room` event on the
 * tab's shared event stream. The room is read once when watching starts and
 * again whenever the stream reconnects, since events sent while it was down
 * are gone. Each event carries the whole room, so the watcher just takes
 * it. Only while the stream is down for good does the stream's own polling
 * fallback read the room again (every 15 s). The screens call watchRoom and
 * nothing else.
 */
import { ApiError } from '../../lib/api';
import { LiveSubscription, type StreamOptions } from '../../lib/stream';
import { getRoom, type Room } from './api';

export interface RoomWatcher {
  /** Each answer, the first one included. */
  room(room: Room): void;
  /** A failed read. A 401, 403 or 404 ends the watching; anything else is tried again by the next read. */
  error(e: unknown): void;
}

/** Starts watching a room; returns the function that stops it. `make` sets the stream's options (tests). */
export function watchRoom(
  code: string,
  watcher: RoomWatcher,
  read: (code: string) => Promise<Room> = getRoom,
  make: Partial<StreamOptions> = {},
): () => void {
  let stopped = false;
  const sub: LiveSubscription = new LiveSubscription(
    {
      events: ['battle_room'],
      onEvent: (_type, data) => {
        const room = (data as { room?: Room } | null)?.room;
        if (!stopped && room && room.code === code) watcher.room(room);
      },
      onReconnect: () => void load(),
      poll: () => load(),
    },
    make,
  );
  const stop = () => {
    stopped = true;
    sub.stop();
  };
  const load = async () => {
    try {
      const room = await read(code);
      if (!stopped) watcher.room(room);
    } catch (e) {
      if (stopped) return;
      watcher.error(e);
      if (e instanceof ApiError && [401, 403, 404].includes(e.status)) stop();
    }
  };
  sub.start();
  void load();
  return stop;
}
