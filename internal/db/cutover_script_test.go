package db_test

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type pgFixture struct {
	t    *testing.T
	base string
}

func (f pgFixture) psql(url string, sql string) string {
	f.t.Helper()
	out, err := exec.Command("psql", url, "--no-psqlrc", "--quiet", "--tuples-only", "--no-align", "--set", "ON_ERROR_STOP=1", "--command", sql).CombinedOutput()
	if err != nil {
		f.t.Fatalf("psql %q: %v\n%s", sql, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f pgFixture) database(sql string) string {
	f.t.Helper()
	var b [5]byte
	_, _ = rand.Read(b[:])
	name := "cutover_" + hex.EncodeToString(b[:])
	f.psql(f.base+"/t12_test", "CREATE DATABASE "+name)
	f.t.Cleanup(func() { f.psql(f.base+"/t12_test", "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") })
	url := f.base + "/" + name
	if sql != "" {
		f.psql(url, sql)
	}
	return url
}

func cutover(t *testing.T, env map[string]string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{filepath.Join("..", "..", "scripts", "db-cutover.sh")}, args...)...)
	cmd.Env = os.Environ()
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	var ee *exec.ExitError
	switch {
	case err == nil:
		return string(out), 0
	case errors.As(err, &ee):
		return string(out), ee.ExitCode()
	}
	t.Fatalf("running the script: %v", err)
	return "", -1
}

func TestDBCutoverCopiesVerifiesAndNeverPrintsTheConnectionString(t *testing.T) {
	url := os.Getenv("T12_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("no test database")
	}
	for _, tool := range []string{"psql", "pg_dump", "pg_restore"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " is not installed")
		}
	}
	base := url[:strings.LastIndex(url, "/")]
	f := pgFixture{t: t, base: base}
	src := f.database(`
CREATE TABLE schema_migrations (version int PRIMARY KEY);
INSERT INTO schema_migrations VALUES (1), (19);
CREATE TABLE log_entries (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, line jsonb NOT NULL);
INSERT INTO log_entries (line) SELECT jsonb_build_object('n', g) FROM generate_series(1, 250) g;
CREATE TABLE documents (kind text, key text, doc jsonb, PRIMARY KEY (kind, key));
INSERT INTO documents VALUES ('a', 'b', '{"x": 1}');
CREATE TABLE db_usage (day date, source text, bytes bigint, calls bigint, PRIMARY KEY (day, source));
INSERT INTO db_usage VALUES (now(), 'ui', 4000000000, 9);`)
	dst := f.database("")
	env := map[string]string{"CUT_FROM": src, "CUT_TO": dst}
	secret := "t12test"
	args := []string{"--from", "env:CUT_FROM", "--to", "env:CUT_TO"}

	out, code := cutover(t, env, args...)
	if code != 2 || !strings.Contains(out, "--yes") || f.psql(dst, "SELECT count(*) FROM pg_stat_user_tables") != "0" {
		t.Fatalf("without --yes nothing is copied: exit %d\n%s", code, out)
	}

	out, code = cutover(t, env, append(args, "--yes")...)
	if code != 0 || !strings.Contains(out, "verified: 3 tables, 253 rows") {
		t.Fatalf("cutover exit %d\n%s", code, out)
	}
	if got := f.psql(dst, "SELECT count(*) FROM log_entries"); got != "250" {
		t.Fatalf("target has %s log entries", got)
	}
	if got := f.psql(dst, "SELECT count(*) FROM db_usage"); got != "0" {
		t.Fatalf("the target's month must start at zero: db_usage has %s rows", got)
	}
	if got := f.psql(dst, "SELECT last_value FROM pg_sequences WHERE sequencename LIKE 'log_entries%'"); got != "250" {
		t.Fatalf("the identity sequence was not carried over: it stands at %s, want 250", got)
	}
	for _, leak := range []string{src, dst, secret} {
		if strings.Contains(out, leak) {
			t.Fatalf("the output holds a secret:\n%s", out)
		}
	}

	if out, code = cutover(t, env, append(args, "--yes")...); code == 0 || !strings.Contains(out, "already has") {
		t.Fatalf("a target with tables must be refused: exit %d\n%s", code, out)
	}
	if out, code = cutover(t, env, append(args, "--verify-only")...); code != 0 {
		t.Fatalf("verify-only on a good copy: exit %d\n%s", code, out)
	}
	envFile := filepath.Join(t.TempDir(), "old.env")
	if err := os.WriteFile(envFile, []byte("OTHER=1\nOLD_URL_UNPOOLED='"+src+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, code = cutover(t, env, "--from", "file:"+envFile+":OLD_URL_UNPOOLED", "--to", "env:CUT_TO", "--verify-only"); code != 0 {
		t.Fatalf("a quoted value of an env file: exit %d\n%s", code, out)
	}
	f.psql(dst, "DELETE FROM documents")
	out, code = cutover(t, env, append(args, "--verify-only")...)
	if code != 1 || !strings.Contains(out, "public.documents") || !strings.Contains(out, "NOT verified") {
		t.Fatalf("a lost row must fail verification and name the table: exit %d\n%s", code, out)
	}

	bad := strings.Replace(src, "t12test", "wrong-password", 1)
	out, code = cutover(t, map[string]string{"CUT_FROM": bad, "CUT_TO": dst}, append(args, "--verify-only")...)
	if code == 0 || strings.Contains(out, "wrong-password") || strings.Contains(out, bad) {
		t.Fatalf("a refused login must not echo the password: exit %d\n%s", code, out)
	}
}
