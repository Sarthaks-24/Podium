-- Bans (v2.2.5, F1): one row per ban, kept after it is lifted or ends. A
-- site ban refuses everything, contests refuses every contest, contest
-- refuses one, battles refuses battles. users rows are never deleted
-- (forget-user anonymises them), so history stays under the placeholder.
CREATE TABLE bans (
  id          INTEGER PRIMARY KEY,
  user_id     INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  scope       TEXT    NOT NULL CHECK (scope IN ('site', 'contests', 'contest', 'battles')),
  contest_id  INTEGER REFERENCES contests (id) ON DELETE CASCADE,
  reason      TEXT    NOT NULL,
  by_user     INTEGER REFERENCES users (id) ON DELETE SET NULL,
  at          INTEGER NOT NULL,
  until       INTEGER,
  lifted_at   INTEGER,
  lifted_by   INTEGER REFERENCES users (id) ON DELETE SET NULL,
  lift_reason TEXT    NOT NULL DEFAULT '',
  CHECK ((scope = 'contest') = (contest_id IS NOT NULL))
) STRICT;

CREATE INDEX bans_by_user ON bans (user_id, scope);

-- The battles block list becomes battles bans. battle_blocks stays, unread.
INSERT INTO bans (user_id, scope, reason, by_user, at)
SELECT user_id, 'battles',
       CASE WHEN trim(reason, ' ' || char(9) || char(10) || char(13)) = ''
            THEN 'Copied from the battles block list' ELSE reason END,
       by_user, at
FROM battle_blocks;
