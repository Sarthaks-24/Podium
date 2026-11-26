-- v2.2.0 stage B: battles. Adds the "Allowed in battles" flag and topics to
-- problems, a nullable handler on jobs (battle jobs name the code that
-- finishes them; every existing job stays null and is finished by its kind),
-- a leaderboard opt-out on users, and the battle_* tables, which only the
-- battles package reads or writes. Additive only: no table is rebuilt and no
-- existing row changes. Times are Unix milliseconds. The previous binary
-- refuses a database that records this migration: rolling back means
-- restoring the pre-upgrade backup.
ALTER TABLE problems ADD COLUMN battle_allowed INTEGER NOT NULL DEFAULT 0 CHECK (battle_allowed IN (0, 1));
ALTER TABLE problems ADD COLUMN battle_topics TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(battle_topics));
ALTER TABLE jobs ADD COLUMN handler TEXT;
ALTER TABLE users ADD COLUMN leaderboards_hidden INTEGER NOT NULL DEFAULT 0 CHECK (leaderboards_hidden IN (0, 1));

CREATE TABLE battle_rooms (
  id             INTEGER PRIMARY KEY,
  code           TEXT    NOT NULL,
  host_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
  state          TEXT    NOT NULL DEFAULT 'waiting' CHECK (state IN ('waiting', 'running', 'ended', 'closed')),
  topics         TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(topics)),
  difficulty     TEXT    NOT NULL DEFAULT 'mixed' CHECK (difficulty IN ('easy', 'medium', 'hard', 'mixed')),
  problem_count  INTEGER NOT NULL CHECK (problem_count >= 1),
  minutes        INTEGER NOT NULL CHECK (minutes >= 1),
  rated_choice   INTEGER NOT NULL DEFAULT 1 CHECK (rated_choice IN (0, 1)),
  created_at     INTEGER NOT NULL,
  started_at     INTEGER,
  ends_at        INTEGER,
  ended_at       INTEGER,
  ended_by       TEXT CHECK (ended_by IN ('timer', 'all_finished', 'host', 'admin')),
  finalised_at   INTEGER,
  rated          INTEGER NOT NULL DEFAULT 0 CHECK (rated IN (0, 1)),
  unrated_reason TEXT CHECK (unrated_reason IN ('host_chose', 'admin_ended', 'host_ended', 'too_few_solvers'))
) STRICT;
-- An open room's code is unique among open rooms and reused after the end;
-- a host has at most one open room.
CREATE UNIQUE INDEX battle_rooms_open_code ON battle_rooms (code) WHERE state IN ('waiting', 'running');
CREATE UNIQUE INDEX battle_rooms_open_host ON battle_rooms (host_id) WHERE state IN ('waiting', 'running');

CREATE TABLE battle_players (
  room_id     INTEGER NOT NULL REFERENCES battle_rooms (id) ON DELETE CASCADE,
  user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  joined_at   INTEGER NOT NULL,
  left_at     INTEGER,
  gave_up_at  INTEGER,
  PRIMARY KEY (room_id, user_id)
) STRICT;
CREATE INDEX battle_players_by_user ON battle_players (user_id);

CREATE TABLE battle_problems (
  room_id     INTEGER NOT NULL REFERENCES battle_rooms (id) ON DELETE CASCADE,
  position    INTEGER NOT NULL CHECK (position >= 1),
  problem_id  INTEGER NOT NULL REFERENCES problems (id),
  revision_id INTEGER NOT NULL REFERENCES problem_revisions (id),
  PRIMARY KEY (room_id, position)
) STRICT;
CREATE INDEX battle_problems_by_problem ON battle_problems (problem_id);

-- verdict is the judge's verdict text, or 'judge_error'; null until judged.
CREATE TABLE battle_submissions (
  id           INTEGER PRIMARY KEY,
  room_id      INTEGER NOT NULL REFERENCES battle_rooms (id) ON DELETE CASCADE,
  user_id      INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  position     INTEGER NOT NULL CHECK (position >= 1),
  problem_id   INTEGER NOT NULL REFERENCES problems (id),
  revision_id  INTEGER NOT NULL REFERENCES problem_revisions (id),
  kind         TEXT    NOT NULL CHECK (kind IN ('submit', 'run')),
  language     TEXT    NOT NULL,
  source       TEXT    NOT NULL,
  created_at   INTEGER NOT NULL,
  judged_at    INTEGER,
  verdict      TEXT,
  failing_test INTEGER,
  solved       INTEGER NOT NULL DEFAULT 0 CHECK (solved IN (0, 1)),
  job_id       INTEGER REFERENCES jobs (id) ON DELETE SET NULL
) STRICT;
-- One unjudged Submit per player per room.
CREATE UNIQUE INDEX battle_submissions_one_pending ON battle_submissions (room_id, user_id) WHERE kind = 'submit' AND verdict IS NULL;
CREATE INDEX battle_submissions_by_player ON battle_submissions (room_id, user_id, position, created_at);
CREATE INDEX battle_submissions_by_job ON battle_submissions (job_id) WHERE job_id IS NOT NULL;

CREATE TABLE battle_drafts (
  room_id    INTEGER NOT NULL REFERENCES battle_rooms (id) ON DELETE CASCADE,
  user_id    INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  position   INTEGER NOT NULL CHECK (position >= 1),
  language   TEXT    NOT NULL,
  source     TEXT    NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (room_id, user_id, position)
) STRICT;

CREATE TABLE battle_names (
  user_id    INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  name       TEXT    NOT NULL,
  name_key   TEXT    NOT NULL UNIQUE,
  updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE battle_ratings (
  user_id     INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  rating      INTEGER NOT NULL DEFAULT 1200,
  battles     INTEGER NOT NULL DEFAULT 0 CHECK (battles >= 0),
  streak      INTEGER NOT NULL DEFAULT 0,
  best_streak INTEGER NOT NULL DEFAULT 0,
  updated_at  INTEGER NOT NULL
) STRICT;

-- before and after are quoted: both are SQL keywords.
CREATE TABLE battle_rating_changes (
  room_id     INTEGER NOT NULL REFERENCES battle_rooms (id) ON DELETE CASCADE,
  user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  "before"    INTEGER NOT NULL,
  "after"     INTEGER NOT NULL,
  place       INTEGER NOT NULL CHECK (place >= 1),
  -- JSON array of the user ids this player was rated against
  opponents   TEXT    NOT NULL DEFAULT '[]' CHECK (json_valid(opponents)),
  weight_note TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (room_id, user_id)
) STRICT;

CREATE TABLE battle_rating_adjustments (
  id        INTEGER PRIMARY KEY,
  user_id   INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  "before"  INTEGER NOT NULL,
  "after"   INTEGER NOT NULL,
  reason    TEXT    NOT NULL,
  by_user   INTEGER REFERENCES users (id) ON DELETE SET NULL,
  at        INTEGER NOT NULL
) STRICT;
CREATE INDEX battle_rating_adjustments_by_user ON battle_rating_adjustments (user_id, at);

CREATE TABLE battle_blocks (
  user_id INTEGER PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
  reason  TEXT    NOT NULL DEFAULT '',
  by_user INTEGER REFERENCES users (id) ON DELETE SET NULL,
  at      INTEGER NOT NULL
) STRICT;
