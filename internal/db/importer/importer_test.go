package importer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func ctx(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return c
}

// writeChain appends one event to the hash-chained JSON-lines log at path as the old file stores wrote it: the
// line is the event with its hash (db.ChainHash) in it. It returns the finished event.
func writeChain(t *testing.T, path, genesis string, ev map[string]any) map[string]any {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	seq, prev := 1, genesis
	if lines := bytes.Split(bytes.TrimSpace(data), []byte("\n")); len(bytes.TrimSpace(data)) > 0 {
		var last map[string]any
		if err := json.Unmarshal(lines[len(lines)-1], &last); err != nil {
			t.Fatal(err)
		}
		seq, prev = len(lines)+1, last["hash"].(string)
	}
	ev["seq"], ev["prev"], ev["ts"] = seq, prev, float64(1767225600+seq)
	line, err := store.Canonical(ev)
	if err != nil {
		t.Fatal(err)
	}
	if ev["hash"], err = db.ChainHash(line); err != nil {
		t.Fatal(err)
	}
	if line, err = store.Canonical(ev); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		t.Fatal(err)
	}
	return ev
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func requestEvent(req, typ string, detail map[string]any) map[string]any {
	ev := map[string]any{"request": req, "type": typ}
	if detail != nil {
		ev["detail"] = detail
	}
	return ev
}

// buildHome writes a state home in the old file layout, by hand: two requests (one with evidence), a run with a
// lane and its own chained log, and a plain JSON-lines log.
func buildHome(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "home")
	for _, req := range []string{"r-20260101-000000-aaaa", "r-20260101-000001-bbbb"} {
		log := filepath.Join(dir, "requests", req, "events.jsonl")
		genesis := importer.RequestGenesis(req)
		writeChain(t, log, genesis, requestEvent(req, record.EvRequestOpened, map[string]any{"title": "x"}))
		for i := range 3 {
			writeChain(t, log, genesis, requestEvent(req, record.EvInput, map[string]any{"i": i, "text": "héllo\n\"quoted\" <tag>"}))
		}
	}
	aaaa := "r-20260101-000000-aaaa"
	evidence := []byte("evidence bytes")
	writeFile(t, filepath.Join(dir, "requests", aaaa, "evidence", "0005-log.txt"), evidence)
	writeChain(t, filepath.Join(dir, "requests", aaaa, "events.jsonl"), importer.RequestGenesis(aaaa), map[string]any{
		"request": aaaa, "lane": "u1", "role": "engineer", "type": record.EvEvidence,
		"detail": map[string]any{"name": "log.txt", "ref": map[string]any{"path": "evidence/0005-log.txt", "sha256": store.SHA256(evidence), "bytes": len(evidence)}}})
	writeFile(t, filepath.Join(dir, "requests", aaaa, "reports", "engineer-green.json"), []byte(`{"role":"engineer"}`))

	run := map[string]any{"task_id": "t-1", "version": 8, "phase": "static", "project": "demo", "lanes": []any{}}
	runJSON, _ := store.Canonical(run)
	writeFile(t, filepath.Join(dir, "runs", "t-1.json"), runJSON)
	for _, typ := range []string{"prepared", "static-ok"} {
		writeChain(t, filepath.Join(dir, "runs", "t-1.events.jsonl"), importer.RunGenesis("t-1"), map[string]any{
			"task_id": "t-1", "phase": "static", "type": typ, "detail": map[string]any{"k": "v"}, "state_sha": "0"})
	}
	writeFile(t, filepath.Join(dir, "runs", "t-1", "lanes", "u1.json"), []byte(`{"unit":"u1","state":"red"}`))
	writeFile(t, filepath.Join(dir, "evidence", "t-1", "out.txt"), []byte("run evidence"))
	writeFile(t, filepath.Join(dir, "config.json"), []byte(`{"repo":"/x","trunk":"main","version":8}`))
	return dir
}

func run(t *testing.T, c *db.Client, home string, opts importer.Options) importer.Report {
	t.Helper()
	rep, err := importer.Run(ctx(t), c, home, opts)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func counts(rep importer.Report, step, what string) int {
	for _, s := range rep.Steps {
		if s.Name == step {
			return s.Counts[what]
		}
	}
	return -1
}

func TestImportCopiesEverythingByteExactAndIsIdempotent(t *testing.T) {
	c := dbtest.New(t)
	home := buildHome(t)
	req := "r-20260101-000000-aaaa"

	rep := run(t, c, home, importer.Options{})
	if rep.Failed() {
		t.Fatalf("import failed: %+v", rep.Steps)
	}
	if got := counts(rep, "events", "events"); got != 5+4+2 {
		t.Fatalf("imported %d events, want 11", got)
	}

	// event logs: byte-exact, and the chain verifies, both with the db's check and the record package's own
	src, err := os.ReadFile(filepath.Join(home, "requests", req, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := c.ReadEvents(ctx(t), importer.RequestStream(req), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	var rebuilt []byte
	for _, r := range rows {
		rebuilt = append(append(rebuilt, r.Line...), '\n')
	}
	if !bytes.Equal(rebuilt, src) {
		t.Fatalf("events.jsonl is not byte-exact in the database:\n%s\nvs\n%s", rebuilt, src)
	}
	if p := db.VerifyChain(rows, importer.RequestGenesis(req)); len(p) != 0 {
		t.Fatalf("db chain check: %v", p)
	}
	// the record package verifies what came back: hash chain, and every evidence ref against its file
	h := record.Home{DB: c, Dir: t.TempDir()}
	if p := h.Verify(req); len(p) != 0 {
		t.Fatalf("record.Verify on the imported request: %v", p)
	}
	runRows, err := c.ReadEvents(ctx(t), importer.RunStream("t-1"), 0, 0)
	if err != nil || len(runRows) != 2 || len(db.VerifyChain(runRows, importer.RunGenesis("t-1"))) != 0 {
		t.Fatalf("run chain: %d rows %v", len(runRows), err)
	}

	// files: evidence keeps its hash, so record.Verify's hash check still holds on what comes back
	evs, err := h.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, ev := range evs {
		if ev.Type != record.EvEvidence {
			continue
		}
		ref := ev.Detail["ref"].(map[string]any)
		row, err := c.QueryRow(ctx(t), `SELECT sha256 FROM files WHERE scope = $1 AND path = $2`, importer.RequestScope(req), ref["path"])
		if err != nil {
			t.Fatalf("evidence file %v: %v", ref["path"], err)
		}
		var sum string
		_ = row.Scan(&sum)
		data, err := c.GetBlob(ctx(t), sum)
		if err != nil || string(data) != "evidence bytes" || sum != ref["sha256"] {
			t.Fatalf("evidence blob: %q %v (sum %s, ref %v)", data, err, sum, ref["sha256"])
		}
		checked++
	}
	if checked != 1 {
		t.Fatalf("checked %d evidence refs", checked)
	}
	for _, scope := range [][2]string{{"request:" + req, "reports/engineer-green.json"}, {"run:t-1", "out.txt"}} {
		if _, err := c.QueryRow(ctx(t), `SELECT 1 FROM files WHERE scope = $1 AND path = $2`, scope[0], scope[1]); err != nil {
			t.Errorf("file %v: %v", scope, err)
		}
	}
	if _, err := c.QueryRow(ctx(t), `SELECT 1 FROM files WHERE path LIKE '%.lock' OR path = 'events.jsonl'`); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("lock files and the event log are not files")
	}

	// runs, lanes, config
	row, err := c.QueryRow(ctx(t), `SELECT version, phase, project, doc->>'task_id' FROM runs WHERE id = 't-1'`)
	var version int
	var phase, project, task string
	if err != nil || row.Scan(&version, &phase, &project, &task) != nil || version != 8 || phase != "static" || project != "demo" || task != "t-1" {
		t.Fatalf("run row: %v %v %v %v %v", version, phase, project, task, err)
	}
	if _, err := c.QueryRow(ctx(t), `SELECT 1 FROM lanes WHERE owner = 't-1' AND unit = 'u1' AND doc->>'state' = 'red'`); err != nil {
		t.Fatalf("lane: %v", err)
	}
	if _, err := c.GetDoc(ctx(t), "home-config", ""); err != nil {
		t.Fatalf("config: %v", err)
	}

	// again: nothing new, nothing changed
	rep = run(t, c, home, importer.Options{})
	if rep.Failed() || counts(rep, "events", "events") != 0 {
		t.Fatalf("second import: failed=%v new events=%d", rep.Failed(), counts(rep, "events", "events"))
	}
	row, _ = c.QueryRow(ctx(t), `SELECT rev FROM runs WHERE id = 't-1'`)
	var rev int
	_ = row.Scan(&rev)
	if rev != 1 {
		t.Fatalf("an unchanged run must not change revision, rev = %d", rev)
	}

	// the log grows on disk: only the new events are imported
	writeChain(t, filepath.Join(home, "requests", req, "events.jsonl"), importer.RequestGenesis(req), requestEvent(req, record.EvAnswer, nil))
	rep = run(t, c, home, importer.Options{Only: []string{"events"}})
	if counts(rep, "events", "events") != 1 {
		t.Fatalf("incremental import: %d", counts(rep, "events", "events"))
	}
}

func TestImportRefusesTamperedAndDivergedLogs(t *testing.T) {
	c := dbtest.New(t)
	home := buildHome(t)
	req := "r-20260101-000001-bbbb"
	path := filepath.Join(home, "requests", req, "events.jsonl")
	good, _ := os.ReadFile(path)

	if err := os.WriteFile(path, bytes.Replace(good, []byte("héllo"), []byte("hello"), 1), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := run(t, c, home, importer.Options{Only: []string{"events"}})
	if !rep.Failed() || !strings.Contains(rep.Steps[0].Err.Error(), "chain verification") {
		t.Fatalf("an edited log must fail verification: %+v", rep.Steps[0])
	}
	if rows, _ := c.ReadEvents(ctx(t), importer.RequestStream(req), 0, 0); len(rows) != 0 {
		t.Fatal("a log that fails verification must not be imported at all")
	}
	if rows, _ := c.ReadEvents(ctx(t), importer.RequestStream("r-20260101-000000-aaaa"), 0, 0); len(rows) != 5 {
		t.Fatal("one bad log must not stop the others")
	}

	// a torn last line is dropped with a warning, the rest imports
	if err := os.WriteFile(path, append(append([]byte{}, good...), []byte(`{"seq":5,"partial`)...), 0o600); err != nil {
		t.Fatal(err)
	}
	rep = run(t, c, home, importer.Options{Only: []string{"events"}})
	if rep.Failed() || len(rep.Steps[0].Warnings) != 1 {
		t.Fatalf("torn tail: %+v", rep.Steps[0])
	}

	// the database has an event the file does not: refuse to overwrite
	if err := os.WriteFile(path, good[:bytes.LastIndexByte(good[:len(good)-1], '\n')+1], 0o600); err != nil {
		t.Fatal(err)
	}
	rep = run(t, c, home, importer.Options{Only: []string{"events"}})
	if !rep.Failed() || !strings.Contains(rep.Steps[0].Err.Error(), "refusing to overwrite") {
		t.Fatalf("a database ahead of the file: %+v", rep.Steps[0])
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	c := dbtest.New(t)
	home := buildHome(t)
	rep := run(t, c, home, importer.Options{DryRun: true})
	if rep.Failed() || counts(rep, "events", "events") != 11 {
		t.Fatalf("dry run: %+v", rep.Steps)
	}
	for _, table := range []string{"events", "files", "blobs", "runs", "lanes", "documents"} {
		row, err := c.QueryRow(ctx(t), `SELECT count(*) FROM `+table)
		var n int
		if err != nil || row.Scan(&n) != nil || n != 0 {
			t.Errorf("dry run left %d rows in %s (%v)", n, table, err)
		}
	}
}

func TestHooksRunInOrderAndReportErrors(t *testing.T) {
	c := dbtest.New(t)
	home := buildHome(t)
	var order []string
	importer.Register("test-late", importer.OrderBoard+1, func(ctx context.Context, e *importer.Env) error {
		order = append(order, "late")
		var cfg map[string]any
		if _, err := e.ReadJSON("config.json", &cfg); err != nil || cfg["trunk"] != "main" {
			t.Errorf("ReadJSON: %v %v", cfg, err)
		}
		e.Count("seen", 1)
		return e.PutDoc(ctx, "hooked", "k", map[string]any{"ok": true})
	})
	importer.Register("test-early-fails", importer.OrderEvents-1, func(ctx context.Context, e *importer.Env) error {
		order = append(order, "early")
		return errors.New("boom")
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Error("registering a step name twice must panic")
			}
		}()
		importer.Register("test-late", 1, nil)
	}()
	rep := run(t, c, home, importer.Options{})
	if len(order) != 2 || order[0] != "early" || order[1] != "late" {
		t.Fatalf("order = %v", order)
	}
	if !rep.Failed() || rep.Steps[0].Name != "test-early-fails" || rep.Steps[0].Err == nil {
		t.Fatalf("a failing step is reported first: %+v", rep.Steps[0])
	}
	if counts(rep, "events", "events") != 11 {
		t.Fatal("a failing step must not stop the others")
	}
	if _, err := c.GetDoc(ctx(t), "hooked", "k"); err != nil {
		t.Fatalf("hook write: %v", err)
	}
}

func TestImportLogIsIdempotent(t *testing.T) {
	c := dbtest.New(t)
	home := filepath.Join(t.TempDir(), "home")
	if err := os.MkdirAll(filepath.Join(home, "observer"), 0o700); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(home, "observer", "log.jsonl")
	if err := os.WriteFile(logPath, []byte("{\"a\":1}\n\nnot json\n{\"a\":2}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	step := func(ctx context.Context, e *importer.Env) error {
		return e.ImportLog(ctx, "observer", "observer/log.jsonl")
	}
	importer.Register("test-log", 5, step)
	for range 3 {
		run(t, c, home, importer.Options{Only: []string{"test-log"}})
		entries, err := c.ReadLog(ctx(t), "observer", 0, 0)
		if err != nil || len(entries) != 2 {
			t.Fatalf("entries = %d (%v), want 2 however many times it runs", len(entries), err)
		}
	}
	if err := os.WriteFile(logPath, []byte("{\"a\":1}\n{\"a\":2}\n{\"a\":3}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run(t, c, home, importer.Options{Only: []string{"test-log"}})
	if entries, _ := c.ReadLog(ctx(t), "observer", 0, 0); len(entries) != 3 {
		t.Fatalf("a changed file is re-imported whole: %d", len(entries))
	}
	// a stream the live factory wrote to is not mixed with
	if _, err := c.AppendLog(ctx(t), "live", map[string]int{"x": 1}); err != nil {
		t.Fatal(err)
	}
	importer.Register("test-log-live", 6, func(ctx context.Context, e *importer.Env) error {
		return e.ImportLog(ctx, "live", "observer/log.jsonl")
	})
	if rep := run(t, c, home, importer.Options{Only: []string{"test-log-live"}}); !rep.Failed() {
		t.Fatal("importing into a stream with live entries must be refused")
	}
}

func TestOnlyOneImportAtATime(t *testing.T) {
	c := dbtest.New(t)
	home := buildHome(t)
	hold, err := c.AcquireLease(ctx(t), "db-import", db.NewOwner("other"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Release(ctx(t))
	if _, err := importer.Run(ctx(t), c, home, importer.Options{}); err == nil || !strings.Contains(err.Error(), "another import") {
		t.Fatalf("concurrent import = %v", err)
	}
}
