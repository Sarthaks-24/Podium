-- v2.2.5 stage B: accept AI drafts for one exact content hash.
-- Additive only; older binaries ignore this table. Rolling back restores the pre-upgrade backup.
CREATE TABLE problem_acceptances (
  id INTEGER PRIMARY KEY,
  problem_id INTEGER NOT NULL REFERENCES problems(id) ON DELETE CASCADE,
  content_hash TEXT NOT NULL,
  reason TEXT NOT NULL,
  by_user INTEGER REFERENCES users(id) ON DELETE SET NULL,
  at INTEGER NOT NULL,
  withdrawn_at INTEGER,
  withdrawn_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
  withdraw_reason TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE UNIQUE INDEX problem_acceptances_live ON problem_acceptances(problem_id) WHERE withdrawn_at IS NULL;

