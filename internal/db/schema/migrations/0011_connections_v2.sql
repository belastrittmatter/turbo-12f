-- Connections are omp and agy only (internal/connections): a separate Claude connection is gone, its job done by the
-- Anthropic key (or sign-in) an omp connection holds. Nothing of the old rows can be moved: they are sealed.
DELETE FROM user_connections WHERE kind = 'claude';
ALTER TABLE user_connections DROP CONSTRAINT user_connections_kind_check;
ALTER TABLE user_connections ADD CONSTRAINT user_connections_kind_check CHECK (kind IN ('github', 'agy', 'omp'));

-- When a run last opened the connection: shown to its owner so they can see their credential is (not) in use.
ALTER TABLE user_connections ADD COLUMN last_used_at timestamptz;
