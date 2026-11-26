-- v2.2.0 stage I: graded contests and contest points. Adds the graded flag
-- to contests (every existing contest stays ungraded by the default) and the
-- contest_points_* tables, which only the points package reads or writes.
-- Additive only: no table is rebuilt and no existing row changes. Times are
-- Unix milliseconds. The previous binary refuses a database that records
-- this migration: rolling back means restoring the pre-upgrade backup.
ALTER TABLE contests ADD COLUMN graded INTEGER NOT NULL DEFAULT 0 CHECK (graded IN (0, 1));

-- One row per graded contest once it was seen final. From then on it is
-- final for good, even if a later extension moves its end.
CREATE TABLE contest_points_finals (
  contest_id INTEGER PRIMARY KEY REFERENCES contests (id) ON DELETE CASCADE,
  final_at   INTEGER NOT NULL
) STRICT;

-- One student's points from one graded contest, with the place and field
-- that earned them. Points never go down; removed_at marks an integrity
-- exclusion, which a reversal clears.
CREATE TABLE contest_points_awards (
  contest_id     INTEGER NOT NULL REFERENCES contests (id) ON DELETE CASCADE,
  user_id        INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  place          INTEGER NOT NULL CHECK (place >= 1),
  field          INTEGER NOT NULL CHECK (field >= 1),
  points         INTEGER NOT NULL CHECK (points >= 0),
  removed_at     INTEGER,
  removed_reason TEXT CHECK (removed_reason IN ('integrity')),
  updated_at     INTEGER NOT NULL,
  PRIMARY KEY (contest_id, user_id)
) STRICT;
CREATE INDEX contest_points_awards_user ON contest_points_awards (user_id);

CREATE TABLE contest_points_adjustments (
  id      INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  delta   INTEGER NOT NULL,
  reason  TEXT    NOT NULL,
  by_user INTEGER REFERENCES users (id) ON DELETE SET NULL,
  at      INTEGER NOT NULL
) STRICT;
CREATE INDEX contest_points_adjustments_user ON contest_points_adjustments (user_id, at);
