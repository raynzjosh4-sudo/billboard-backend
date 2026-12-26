-- Optional migration to store avatar dimensions as dedicated columns on users.
-- Safe to run multiple times (IF NOT EXISTS).
ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_width INT NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN IF NOT EXISTS avatar_height INT NOT NULL DEFAULT 0;
