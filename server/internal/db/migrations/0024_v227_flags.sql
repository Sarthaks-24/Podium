-- v2.2.7 suspicious flags, incoming flag policy, and live per-contest side panel mode (V227-65, V227-66, V227-70).
ALTER TABLE contests ADD COLUMN flag_policy TEXT NOT NULL DEFAULT 'review' CHECK (flag_policy IN ('review','approve','decline'));
ALTER TABLE contests ADD COLUMN panel_mode TEXT NOT NULL DEFAULT 'flag' CHECK (panel_mode IN ('off','flag','cover'));

CREATE TABLE exam_flags (
  id INTEGER PRIMARY KEY,
  contest_id INTEGER NOT NULL REFERENCES contests(id) ON DELETE CASCADE,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  client_id TEXT NOT NULL CHECK (length(client_id) BETWEEN 1 AND 64),
  window_id TEXT NOT NULL CHECK (length(window_id) BETWEEN 1 AND 64),
  kind TEXT NOT NULL CHECK (length(kind) BETWEEN 1 AND 32),
  page_w INTEGER NOT NULL CHECK (page_w BETWEEN 0 AND 100000),
  page_h INTEGER NOT NULL CHECK (page_h BETWEEN 0 AND 100000),
  screen_w INTEGER NOT NULL CHECK (screen_w BETWEEN 0 AND 100000),
  screen_h INTEGER NOT NULL CHECK (screen_h BETWEEN 0 AND 100000),
  at INTEGER NOT NULL,
  client_at INTEGER,
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','declined')),
  auto INTEGER NOT NULL DEFAULT 0 CHECK (auto IN (0,1)),
  reviewed_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
  reviewed_at INTEGER,
  reason TEXT NOT NULL DEFAULT '',
  UNIQUE (contest_id, user_id, client_id),
  CHECK ((state = 'pending' AND auto = 0 AND reviewed_by IS NULL AND reviewed_at IS NULL)
    OR (state <> 'pending' AND reviewed_at IS NOT NULL AND (auto = 0 OR reviewed_by IS NULL)))
) STRICT;

CREATE INDEX exam_flags_contest ON exam_flags (contest_id, state, at DESC);
