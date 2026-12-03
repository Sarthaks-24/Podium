-- v2.2.5 exam mode: the contest setting, per-attempt exit state, the exit log and the signs log.
ALTER TABLE contests ADD COLUMN exam_mode INTEGER NOT NULL DEFAULT 0 CHECK (exam_mode IN (0,1));
ALTER TABLE contests ADD COLUMN exam_exit_limit INTEGER NOT NULL DEFAULT 3 CHECK (exam_exit_limit BETWEEN 0 AND 20);
ALTER TABLE contests ADD COLUMN exam_on_limit TEXT NOT NULL DEFAULT 'end' CHECK (exam_on_limit IN ('end','record'));

ALTER TABLE contest_starts ADD COLUMN ended_early_at INTEGER;
ALTER TABLE contest_starts ADD COLUMN exits_reset_at INTEGER NOT NULL DEFAULT 0;
-- null means the contest limit
ALTER TABLE contest_starts ADD COLUMN exit_allowance INTEGER;
ALTER TABLE contest_starts ADD COLUMN exempt INTEGER NOT NULL DEFAULT 0;
ALTER TABLE contest_starts ADD COLUMN window_id TEXT NOT NULL DEFAULT '';

CREATE TABLE exam_exits (
  contest_id INTEGER NOT NULL,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  client_id TEXT NOT NULL,
  window_id TEXT NOT NULL,
  at INTEGER NOT NULL,
  client_at INTEGER,
  UNIQUE (contest_id, user_id, client_id)
);
CREATE INDEX exam_exits_user ON exam_exits (contest_id, user_id);

CREATE TABLE exam_signals (
  id INTEGER PRIMARY KEY,
  contest_id INTEGER NOT NULL,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('devtools_key','window_take_over')),
  window_id TEXT NOT NULL,
  at INTEGER NOT NULL
);
CREATE INDEX exam_signals_user ON exam_signals (contest_id, user_id);
