package neonlocal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const connURL = "postgres://t12:pw@127.0.0.1:54328/t12_test"

func start(t *testing.T, script func(sql string, params []*string) reply) (*httptest.Server, *fakePG) {
	t.Helper()
	pg := newFakePG(t, script)
	srv, err := New(Config{Network: "tcp", Addr: pg.addr(), MaxConns: 4})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	t.Cleanup(func() { hs.Close(); srv.Close() })
	return hs, pg
}

func post(t *testing.T, url, body string, headers map[string]string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, url+"/sql", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Neon-Connection-String", connURL)
	for k, v := range headers {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	return resp.StatusCode, string(b)
}

func echo(sql string, params []*string) reply {
	switch {
	case strings.HasPrefix(sql, "boom"):
		return reply{err: errBody("S", "ERROR", "V", "ERROR", "C", "23505", "M", "duplicate key value violates unique constraint \"u_name_key\"", "n", "u_name_key", "t", "u")}
	case strings.HasPrefix(sql, "insert"):
		return reply{tag: "INSERT 0 3"}
	case strings.HasPrefix(sql, "create"):
		return reply{tag: "CREATE TABLE"}
	}
	row := []*string{sp(sql)}
	for _, p := range params {
		row = append(row, p)
	}
	return reply{fields: [][2]any{{"sql", uint32(25)}}, rows: [][]*string{row[:1]}, tag: "SELECT 1"}
}

func TestSingleQuery(t *testing.T) {
	hs, pg := start(t, echo)
	status, body := post(t, hs.URL, `{"query":"select $1","params":["x",null]}`, map[string]string{"Neon-Raw-Text-Output": "true", "Neon-Array-Mode": "true"})
	if status != 200 || !strings.Contains(body, `"rows":[["select $1"]]`) || !strings.Contains(body, `"command":"SELECT"`) || !strings.Contains(body, `"rowCount":1`) {
		t.Fatalf("%d %s", status, body)
	}
	if strings.HasPrefix(body, `{"results"`) {
		t.Fatal("a single query is not wrapped in results")
	}
	if got := pg.statements(); len(got) != 2 || got[0] != "sql: select $1" || got[1] != "simple: DISCARD ALL" {
		t.Fatalf("statements = %q (a single query runs by itself, no BEGIN; the connection is reset after)", got)
	}
	status, body = post(t, hs.URL, `{"query":"insert"}`, map[string]string{"Neon-Raw-Text-Output": "true"})
	if status != 200 || !strings.Contains(body, `"command":"INSERT"`) || !strings.Contains(body, `"rowCount":3`) || !strings.Contains(body, `"rowAsArray":false`) {
		t.Fatalf("%d %s", status, body)
	}
}

func TestBatchIsOneTransaction(t *testing.T) {
	hs, pg := start(t, echo)
	status, body := post(t, hs.URL, `{"queries":[{"query":"select a","params":[]},{"query":"insert","params":[]},{"query":"create t","params":[]}]}`, map[string]string{
		"Neon-Raw-Text-Output": "true", "Neon-Array-Mode": "true", "Neon-Batch-Isolation-Level": "Serializable", "Neon-Batch-Read-Only": "true", "Neon-Batch-Deferrable": "true",
	})
	if status != 200 || !strings.HasPrefix(body, `{"results":[{"command":"SELECT"`) || strings.Count(body, `"rowAsArray":true`) != 3 || !strings.Contains(body, `"rowCount":null`) {
		t.Fatalf("%d %s", status, body)
	}
	want := []string{"simple: BEGIN ISOLATION LEVEL SERIALIZABLE READ ONLY DEFERRABLE", "sql: select a", "sql: insert", "sql: create t", "simple: COMMIT", "simple: DISCARD ALL"}
	if got := pg.statements(); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("statements\n got %q\nwant %q", got, want)
	}
}

func TestBatchErrorRollsBackAndReportsTheErrorAs400(t *testing.T) {
	hs, pg := start(t, echo)
	status, body := post(t, hs.URL, `{"queries":[{"query":"insert"},{"query":"boom"},{"query":"select never"}]}`, nil)
	if status != 400 || !strings.Contains(body, `"code":"23505"`) || !strings.Contains(body, `"constraint":"u_name_key"`) || !strings.Contains(body, `"table":"u"`) || strings.Contains(body, "results") {
		t.Fatalf("%d %s", status, body)
	}
	want := "simple: BEGIN|sql: insert|sql: boom|simple: ROLLBACK|simple: DISCARD ALL"
	if got := strings.Join(pg.statements(), "|"); got != want {
		t.Fatalf("statements\n got %s\nwant %s (the failed batch is rolled back, nothing after the error runs)", got, want)
	}
}

func TestSingleQueryErrorIs400WithSQLState(t *testing.T) {
	hs, _ := start(t, echo)
	status, body := post(t, hs.URL, `{"query":"boom"}`, nil)
	if status != 400 || !strings.HasPrefix(body, `{"message":"duplicate key value violates unique constraint \"u_name_key\"","code":"23505"`) {
		t.Fatalf("%d %s", status, body)
	}
}

func TestBadRequestsAre400(t *testing.T) {
	hs, pg := start(t, echo)
	for name, c := range map[string]struct {
		body    string
		headers map[string]string
		want    string
	}{
		"no connection string": {`{"query":"select 1"}`, map[string]string{"Neon-Connection-String": ""}, "Neon-Connection-String"},
		"neon host":            {`{"query":"select 1"}`, map[string]string{"Neon-Connection-String": "postgres://u:p@ep-x-pooler.neon.tech/neondb"}, "T12_TEST_DATABASE_URL"},
		"bad json":             {`{`, nil, "invalid request body"},
		"no query":             {`{"params":[]}`, nil, "missing"},
		"bad isolation":        {`{"queries":[]}`, map[string]string{"Neon-Batch-Isolation-Level": "Snapshot"}, "Neon-Batch-Isolation-Level"},
	} {
		status, body := post(t, hs.URL, c.body, c.headers)
		if status != 400 || !strings.Contains(body, c.want) || !strings.HasPrefix(body, `{"message":`) {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if got := pg.statements(); len(got) != 0 {
		t.Fatalf("a refused request reached Postgres: %q", got)
	}
	resp, err := http.Get(hs.URL + "/other")
	if err != nil || resp.StatusCode != 404 {
		t.Fatalf("GET /other = %v, %v", resp, err)
	}
	resp.Body.Close()
}

func TestConnectionsAreReusedAndReset(t *testing.T) {
	hs, pg := start(t, echo)
	for range 3 {
		if status, body := post(t, hs.URL, `{"query":"select 1"}`, nil); status != 200 {
			t.Fatalf("%d %s", status, body)
		}
	}
	if n := pg.dialCount(); n != 1 {
		t.Fatalf("dialled %d times for 3 sequential requests, want 1", n)
	}
	want := "sql: select 1|simple: DISCARD ALL|sql: select 1|simple: DISCARD ALL|sql: select 1|simple: DISCARD ALL"
	if got := strings.Join(pg.statements(), "|"); got != want {
		t.Fatalf("got %s", got)
	}
	// a different login gets its own connection
	post(t, hs.URL, `{"query":"select 1"}`, map[string]string{"Neon-Connection-String": "postgres://other:pw@127.0.0.1:54328/t12_test"})
	if n := pg.dialCount(); n != 2 {
		t.Fatalf("dials = %d, want 2", n)
	}
}

func TestStartupParametersFollowTheConnectionString(t *testing.T) {
	hs, pg := start(t, echo)
	post(t, hs.URL, `{"query":"select 1"}`, map[string]string{"Neon-Connection-String": connURL + "?options=-c%20search_path%3Dxyz"})
	pg.mu.Lock()
	defer pg.mu.Unlock()
	kv := pg.startup[0]
	if kv["user"] != "t12" || kv["database"] != "t12_test" || kv["options"] != "-c search_path=xyz" || kv["TimeZone"] != "GMT" || kv["client_encoding"] != "UTF8" || kv["bytea_output"] != "hex" {
		t.Fatalf("startup = %v", kv)
	}
}

func TestUnreachablePostgresIsRetryable503(t *testing.T) {
	srv, err := New(Config{Network: "tcp", Addr: "127.0.0.1:1"})
	if err != nil {
		t.Fatal(err)
	}
	hs := httptest.NewServer(srv)
	defer hs.Close()
	status, body := post(t, hs.URL, `{"query":"select 1"}`, nil)
	if status != 503 || !strings.Contains(body, `"neon:retryable":true`) {
		t.Fatalf("%d %s", status, body)
	}
}

func TestRefusesAnUpstreamOffThisMachine(t *testing.T) {
	if _, err := New(Config{Network: "tcp", Addr: "db.example.com:5432"}); err == nil {
		t.Fatal("the shim speaks no TLS; a remote upstream must be refused")
	}
	if _, err := New(Config{Network: "udp", Addr: "127.0.0.1:1"}); err == nil {
		t.Fatal("unknown network accepted")
	}
}

// The real client against the shim: the headers and bodies internal/db sends are the ones the shim understands, a
// scoped client's SET LOCAL batch works, and a database error comes back typed.
func TestDBClientThroughTheShim(t *testing.T) {
	hs, pg := start(t, echo)
	c, err := db.New(db.Config{URL: connURL, Endpoint: hs.URL + "/sql", Schema: "t_abc", Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	row, err := c.QueryRow(ctx, "select $1", "v")
	if err != nil {
		t.Fatal(err)
	}
	var got string
	if err := row.Scan(&got); err != nil || got != "select $1" {
		t.Fatalf("row = %q, %v", got, err)
	}
	want := "simple: BEGIN|sql: SET LOCAL search_path TO \"t_abc\"|sql: select $1|simple: COMMIT"
	if s := strings.Join(pg.statements(), "|"); !strings.HasPrefix(s, want) {
		t.Fatalf("statements = %s", s)
	}
	res, err := c.Exec(ctx, "insert")
	if err != nil || res.Affected != 3 || res.Command != "INSERT" {
		t.Fatalf("insert = %+v, %v", res, err)
	}
	results, err := c.BatchWith(ctx, db.BatchOptions{Isolation: "RepeatableRead", ReadOnly: true}, db.S("create t"))
	if err != nil || len(results) != 1 || results[0].Command != "CREATE" {
		t.Fatalf("batch = %+v, %v", results, err)
	}
	if s := strings.Join(pg.statements(), "|"); !strings.Contains(s, "simple: BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY|sql: SET LOCAL search_path TO \"t_abc\"|sql: create t|simple: COMMIT") {
		t.Fatalf("statements = %s", s)
	}
	_, err = c.Exec(ctx, "boom")
	var de *db.Error
	if !errors.As(err, &de) || !errors.Is(err, db.ErrUnique) || de.Constraint != "u_name_key" || de.Table != "u" || de.Status != 400 {
		t.Fatalf("err = %#v", err)
	}
}
