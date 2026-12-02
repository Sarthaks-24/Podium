ALTER TABLE contests ADD COLUMN unlimited_submissions INTEGER NOT NULL DEFAULT 0 CHECK (unlimited_submissions IN (0, 1));
