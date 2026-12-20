-- v3.0.0 Sheru: Safe Exam Browser mode schema (contests SEB columns,
-- contest-scoped sessions, seb_runs, seb_students, seb_waivers and seb_flags).
-- Additive only; defaults on every added NOT NULL column.

ALTER TABLE contests ADD COLUMN seb_required INTEGER NOT NULL DEFAULT 0 CHECK (seb_required IN (0, 1));
ALTER TABLE contests ADD COLUMN seb_settings TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(seb_settings));
ALTER TABLE contests ADD COLUMN seb_settings_version INTEGER NOT NULL DEFAULT 1 CHECK (seb_settings_version >= 1);
ALTER TABLE contests ADD COLUMN seb_master_code TEXT;
ALTER TABLE contests ADD COLUMN seb_master_frozen_at INTEGER;
ALTER TABLE contests ADD COLUMN seb_quit_path TEXT;

CREATE UNIQUE INDEX contests_seb_quit_path ON contests (seb_quit_path) WHERE seb_quit_path IS NOT NULL;

ALTER TABLE sessions ADD COLUMN scope_contest_id INTEGER REFERENCES contests (id) ON DELETE CASCADE;

CREATE INDEX sessions_by_scope_contest ON sessions (scope_contest_id) WHERE scope_contest_id IS NOT NULL;

CREATE TABLE seb_runs (
  id                    INTEGER PRIMARY KEY,
  contest_id            INTEGER NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
  user_id               INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  -- nulled on use, when replaced or at contest end
  password              TEXT,
  -- one-use 10-minute file token; kept after the serving GET so a repeat gets 410, nulled at login, expiry or contest end
  file_token            TEXT,
  file_token_expires_at INTEGER,
  file_fetched_at       INTEGER,
  file_fetch_user_agent TEXT    NOT NULL DEFAULT '',
  -- Config Key of the file the one serving GET returned (V300-84)
  file_config_key       TEXT    NOT NULL DEFAULT '',
  made_at               INTEGER NOT NULL,
  used_at               INTEGER,
  session_id            TEXT    REFERENCES sessions (id) ON DELETE SET NULL,
  client_hash           TEXT    NOT NULL DEFAULT '',
  config_key            TEXT    NOT NULL DEFAULT '',
  browser_exam_key      TEXT    NOT NULL DEFAULT '',
  key_unverified        INTEGER NOT NULL DEFAULT 0 CHECK (key_unverified IN (0, 1)),
  -- seb_version and user_agent are shown to staff only (V300-41)
  seb_version           TEXT    NOT NULL DEFAULT '',
  user_agent            TEXT    NOT NULL DEFAULT '',
  ended_at              INTEGER,
  end_reason            TEXT    NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX seb_runs_user ON seb_runs (contest_id, user_id, used_at);
CREATE UNIQUE INDEX seb_runs_active ON seb_runs (contest_id, user_id) WHERE used_at IS NOT NULL AND ended_at IS NULL;
CREATE UNIQUE INDEX seb_runs_unused ON seb_runs (contest_id, user_id) WHERE used_at IS NULL AND ended_at IS NULL;
CREATE UNIQUE INDEX seb_runs_file_token ON seb_runs (file_token) WHERE file_token IS NOT NULL;

CREATE TABLE seb_students (
  contest_id        INTEGER NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
  user_id           INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  -- nulled at contest end
  exit_pin          TEXT,
  exit_state        TEXT    NOT NULL DEFAULT 'none' CHECK (exit_state IN ('none', 'pending', 'consumed')),
  pending_at        INTEGER,
  pin_guesses       INTEGER NOT NULL DEFAULT 0 CHECK (pin_guesses >= 0),
  pin_window_start  INTEGER,
  pin_blocked_until INTEGER,
  last_seen_at      INTEGER,
  reconnects_used   INTEGER NOT NULL DEFAULT 0 CHECK (reconnects_used >= 0),
  reconnect_limit   INTEGER NOT NULL DEFAULT 2 CHECK (reconnect_limit >= 0),
  PRIMARY KEY (contest_id, user_id)
) STRICT;

CREATE TABLE seb_waivers (
  id         INTEGER PRIMARY KEY,
  contest_id INTEGER NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
  -- NULL means Turn off SEB for everyone (V300-64)
  user_id    INTEGER REFERENCES users (id) ON DELETE CASCADE,
  granted_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
  granted_at INTEGER NOT NULL,
  reason     TEXT    NOT NULL CHECK (length(reason) >= 1),
  ended_at   INTEGER,
  ended_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
  end_reason TEXT    NOT NULL DEFAULT ''
) STRICT;

CREATE INDEX seb_waivers_contest ON seb_waivers (contest_id, user_id, ended_at);
CREATE UNIQUE INDEX seb_waivers_open_user ON seb_waivers (contest_id, user_id) WHERE user_id IS NOT NULL AND ended_at IS NULL;
CREATE UNIQUE INDEX seb_waivers_open_contest ON seb_waivers (contest_id) WHERE user_id IS NULL AND ended_at IS NULL;

CREATE TABLE seb_flags (
  id          INTEGER PRIMARY KEY,
  contest_id  INTEGER NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
  -- NULL for contest-level flags such as seb_not_in_seb (V300-58)
  user_id     INTEGER REFERENCES users (id) ON DELETE CASCADE,
  kind        TEXT    NOT NULL CHECK (length(kind) BETWEEN 1 AND 32),
  detail      TEXT    NOT NULL DEFAULT '',
  client_hash TEXT    NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL,
  state       TEXT    NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'approved', 'declined')),
  auto        INTEGER NOT NULL DEFAULT 0 CHECK (auto IN (0, 1)),
  reviewed_by INTEGER REFERENCES users (id) ON DELETE SET NULL,
  reviewed_at INTEGER,
  reason      TEXT    NOT NULL DEFAULT '',
  CHECK ((state = 'pending' AND auto = 0 AND reviewed_by IS NULL AND reviewed_at IS NULL)
    OR (state <> 'pending' AND reviewed_at IS NOT NULL AND (auto = 0 OR reviewed_by IS NULL)))
) STRICT;

CREATE INDEX seb_flags_contest ON seb_flags (contest_id, state, created_at DESC);
CREATE INDEX seb_flags_user ON seb_flags (contest_id, user_id, created_at DESC);
CREATE INDEX seb_flags_not_in_seb ON seb_flags (contest_id, kind, client_hash, created_at DESC) WHERE user_id IS NULL;

-- Every student file fetch, served or refused, with its user agent (V300-81).
-- No token or secret is stored here.
CREATE TABLE seb_file_fetches (
  id         INTEGER PRIMARY KEY,
  contest_id INTEGER NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
  user_id    INTEGER REFERENCES users (id) ON DELETE SET NULL,
  method     TEXT    NOT NULL,
  outcome    TEXT    NOT NULL CHECK (outcome IN ('head_ok', 'served', 'gone', 'refused')),
  user_agent TEXT    NOT NULL DEFAULT '',
  at         INTEGER NOT NULL
) STRICT;

CREATE INDEX seb_file_fetches_contest ON seb_file_fetches (contest_id, at);
