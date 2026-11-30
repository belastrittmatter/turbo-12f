package schema_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	return c
}

func TestMigrationsAreNumberedAndChecksummed(t *testing.T) {
	all, err := schema.All()
	if err != nil || len(all) == 0 {
		t.Fatalf("All: %v %v", all, err)
	}
	for i, m := range all {
		if m.Version != i+1 || m.Checksum == "" || strings.Contains(m.SQL, "t12mig") {
			t.Errorf("migration %+v", m.Version)
		}
	}
	if schema.Latest() != len(all) {
		t.Fatal("Latest")
	}
}

func tableNames(t *testing.T, c *db.Client) []string {
	t.Helper()
	res, err := c.Query(ctx(t), `SELECT table_name FROM information_schema.tables WHERE table_schema = current_schema() ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := db.Collect(res, func(r db.Row) (string, error) {
		var s string
		return s, r.Scan(&s)
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestMigrateIsIdempotent(t *testing.T) {
	c := dbtest.Scratch(t)
	did, err := schema.Migrate(ctx(t), c)
	if err != nil || len(did) != schema.Latest() {
		t.Fatalf("first run applied %v (%v), want all %d", did, err, schema.Latest())
	}
	tables := tableNames(t, c)
	for _, want := range []string{
		"leases", "events", "blobs", "blob_chunks", "files", "documents", "log_entries", "outbox",
		"users", "auth_tokens", "sessions", "team_access_requests", "team_members", "workspaces", "testers", "github_oauth_states",
		"projects", "project_snapshots", "project_env_vars", "conversations", "runs", "lanes", "decisions", "role_reports",
		"approvals", "cloud_jobs", "cloud_tasks", "board_issues", "board_sync",
		"agent_spans", "human_waits", "sloppiness_samples", "schema_migrations",
	} {
		if !slices.Contains(tables, want) {
			t.Errorf("table %s is missing", want)
		}
	}
	for range 2 {
		if did, err := schema.Migrate(ctx(t), c); err != nil || len(did) != 0 {
			t.Fatalf("rerun applied %v (%v), want nothing", did, err)
		}
	}
	if got := tableNames(t, c); !slices.Equal(got, tables) {
		t.Fatalf("rerun changed the tables: %v vs %v", got, tables)
	}
	res, err := c.Query(ctx(t), `SELECT count(*) FROM schema_migrations`)
	var n int
	if err != nil || res.Row(0).Scan(&n) != nil || n != schema.Latest() {
		t.Fatalf("ledger rows = %d, want %d (%v)", n, schema.Latest(), err)
	}
}

// Several processes start at once: the advisory lock makes one apply and the rest find nothing to do.
func TestMigrateConcurrent(t *testing.T) {
	c := dbtest.Scratch(t)
	const n = 6
	var wg sync.WaitGroup
	applied := make([]int, n)
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			did, err := schema.Migrate(ctx(t), c)
			if err != nil {
				t.Error(err)
			}
			applied[i] = len(did)
		}()
	}
	close(start)
	wg.Wait()
	total := 0
	for _, a := range applied {
		total += a
	}
	if total != schema.Latest() {
		t.Fatalf("each migration must be applied exactly once across %d racers: applied %v", n, applied)
	}
}

func TestMigrateRefusesEditedMigration(t *testing.T) {
	c := dbtest.Scratch(t)
	if _, err := schema.Migrate(ctx(t), c); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx(t), `UPDATE schema_migrations SET checksum = 'edited' WHERE version = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := schema.Migrate(ctx(t), c); err == nil || !strings.Contains(err.Error(), "edited") {
		t.Fatalf("a migration whose checksum changed must be refused: %v", err)
	}
}

func TestSchemaConstraints(t *testing.T) {
	c := dbtest.New(t)
	bad := func(name, sql string, args ...any) {
		t.Helper()
		if _, err := c.Exec(ctx(t), sql, args...); err == nil {
			t.Errorf("%s: want a constraint violation", name)
		}
	}
	good := func(name, sql string, args ...any) {
		t.Helper()
		if _, err := c.Exec(ctx(t), sql, args...); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	good("issue", `INSERT INTO board_issues (id, project, number, title, col, position, confidence, assignee, gh_repository, gh_number)
		VALUES ('i1', 'p', 1, 't', 'implement', 1.5, 5, 'a@b.c', 'o/r', 7)`)
	bad("confidence above 5", `INSERT INTO board_issues (id, project, number, title, confidence) VALUES ('i2', 'p', 2, 't', 6)`)
	bad("confidence below 0", `INSERT INTO board_issues (id, project, number, title, confidence) VALUES ('i3', 'p', 3, 't', -1)`)
	bad("unknown column", `INSERT INTO board_issues (id, project, number, title, col) VALUES ('i4', 'p', 4, 't', 'doing')`)
	bad("one board issue per GitHub issue", `INSERT INTO board_issues (id, project, number, title, gh_repository, gh_number) VALUES ('i5', 'q', 1, 't', 'o/r', 7)`)
	good("issue without a GitHub link twice", `INSERT INTO board_issues (id, project, number, title) VALUES ('i6', 'p', 6, 't'), ('i7', 'p', 7, 't')`)

	good("span", `INSERT INTO agent_spans (span_id, conversation_id, run_id, lane, role, mode, harness, model, started_at, ended_at,
		tokens_in, tokens_out, tokens_cache_read, tokens_cache_write, cost_usd, tool_calls, tool_failures, exit, error)
		VALUES ('s1', 'r-1', 'run-1', 'u1', 'engineer', 'green', 'omp', 'm', '2026-01-01T00:00:00Z', '2026-01-01T00:01:00Z', 10, 20, 30, 40, 0.012345, 5, 1, 'ok', '')`)
	bad("span ends before it starts", `INSERT INTO agent_spans (span_id, started_at, ended_at) VALUES ('s2', '2026-01-01T00:01:00Z', '2026-01-01T00:00:00Z')`)
	bad("wait answered before asked", `INSERT INTO human_waits (wait_id, asked_at, answered_at) VALUES ('w1', '2026-01-01T00:01:00Z', '2026-01-01T00:00:00Z')`)
	good("sample", `INSERT INTO sloppiness_samples (scope, metric, value, unit, project, conversation_id, run_id, source, sample_key)
		VALUES ('ui', 'contrast_failures', 3, 'count', 'p', 'r-1', 'run-1', 'uicheck', 'k1')`)
	bad("sample scope", `INSERT INTO sloppiness_samples (scope, metric, value) VALUES ('vibes', 'm', 1)`)
	bad("duplicate sample key", `INSERT INTO sloppiness_samples (scope, metric, value, sample_key) VALUES ('code', 'm', 1, 'k1')`)

	good("user", `INSERT INTO users (email, handle, tailscale) VALUES ('a@b.c', 'Ann', 'ann@ts')`)
	bad("handle is unique ignoring case", `INSERT INTO users (email, handle) VALUES ('d@e.f', 'ann')`)
	good("two users without a handle", `INSERT INTO users (email) VALUES ('g@h.i'), ('j@k.l')`)
	bad("team level", `INSERT INTO team_members (team, email, level) VALUES ('t', 'a@b.c', 'owner')`)
	bad("session needs a user", `INSERT INTO sessions (id, email, expires_at) VALUES ('s', 'nobody@x.y', now())`)
	bad("files point at a blob", `INSERT INTO files (scope, path, sha256, bytes) VALUES ('request:r', 'a', 'nope', 1)`)
}
