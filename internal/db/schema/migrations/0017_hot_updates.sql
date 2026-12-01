-- An index on a column every UPDATE changes turns off heap-only (HOT) updates for that table: each lease renewal and
-- each job update wrote a new index entry and left a dead tuple behind (production: 0 of 1,099 lease updates and 36
-- of 780 job updates were HOT). No query reads either index: leases are found by name (the primary key) and the
-- live-lease view scans the few rows there are; jobs are read by key.
DROP INDEX IF EXISTS leases_expires_idx;
DROP INDEX IF EXISTS cloud_jobs_project_idx;
