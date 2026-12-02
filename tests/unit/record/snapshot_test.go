package record_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

const snapshotEvery = 10

// padding is text that packs well, so a log of it is far bigger than its snapshot.
var padding = strings.Repeat("the quick brown fox jumps over the lazy dog; ", 90)

func appendInputs(t *testing.T, h record.Home, from, to int) {
	t.Helper()
	for i := from; i < to; i++ {
		if _, err := h.Append(req, record.Event{Type: record.EvInput, Detail: map[string]any{"i": i, "text": padding}}); err != nil {
			t.Fatal(err)
		}
	}
}

// coldHome is a process that has just started: the same database, nothing in memory.
func coldHome(t *testing.T, h record.Home) record.Home {
	t.Helper()
	c, err := h.DB.WithSchema(h.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	cold, err := record.Open(c, h.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return cold.WithEventCache().WithSnapshotEvery(snapshotEvery)
}

func sameEvents(t *testing.T, got, want []record.Event) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Fatalf("events differ:\n got %.300s\nwant %.300s", g, w)
	}
}

// snapshotted is a home with a log of 40 events, a snapshot of it stored, and the events a full read gives.
func snapshotted(t *testing.T) (home record.Home, want []record.Event) {
	t.Helper()
	home = newHome(t)
	appendInputs(t, home, 0, 39)
	web := home.WithEventCache().WithSnapshotEvery(snapshotEvery)
	if _, err := web.Events(req); err != nil {
		t.Fatal(err)
	}
	if _, err := home.DB.GetDoc(t.Context(), record.KindLogSnapshot, req); err != nil {
		t.Fatalf("no snapshot stored after a process read 40 events: %v", err)
	}
	want, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	return home, want
}

func TestAColdReaderStartsFromTheSnapshotAndReadsOnlyTheEventsAfterIt(t *testing.T) {
	t.Parallel()
	home, want := snapshotted(t)

	whole := coldHome(t, home)
	if _, err := home.DB.ExecIdem(t.Context(), `DELETE FROM documents WHERE kind = $1`, record.KindLogSnapshot); err != nil {
		t.Fatal(err)
	}
	b := whole.DB.Bytes()
	if _, err := whole.Events(req); err != nil {
		t.Fatal(err)
	}
	wholeBytes := whole.DB.Bytes() - b

	// Put the snapshot back, and let the log move past it.
	web := home.WithEventCache().WithSnapshotEvery(snapshotEvery)
	web.ForgetEvents(req)
	if _, err := web.Events(req); err != nil {
		t.Fatal(err)
	}
	appendInputs(t, home, 39, 43)
	want, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}

	cold := coldHome(t, home)
	b = cold.DB.Bytes()
	got, err := cold.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	sameEvents(t, got, want)
	if read := cold.DB.Bytes() - b; read > wholeBytes/3 {
		t.Fatalf("a cold reader with a snapshot read %d bytes; the whole log is %d", read, wholeBytes)
	}
}

func TestASnapshotOfALogThatWasRewrittenIsIgnored(t *testing.T) {
	t.Parallel()
	home, _ := snapshotted(t)

	// Same length, other events: the stamp (seq and hash of the last event) no longer holds.
	recordtest.Restamp(t, home, req, map[int]time.Time{3: time.Unix(1_700_000_000, 0)})
	want, err := home.Events(req)
	if err != nil {
		t.Fatal(err)
	}
	got, err := coldHome(t, home).Events(req)
	if err != nil {
		t.Fatal(err)
	}
	sameEvents(t, got, want)
	if int64(got[3].TS) != 1_700_000_000 {
		t.Fatalf("the cold reader showed the snapshot's event 4 (ts %v), not the log's", got[3].TS)
	}

	// A log that was cut shorter than its snapshot.
	dbtest.ClearEvents(t, home.DB, record.RequestStream(req))
	if got, _ := coldHome(t, home).Events(req); len(got) != 0 {
		t.Fatalf("a cold reader showed %d events of a log that is gone", len(got))
	}
}

func TestASnapshotThatCannotBeTrustedIsIgnored(t *testing.T) {
	t.Parallel()
	home, want := snapshotted(t)
	for name, change := range map[string]string{
		"another format": `UPDATE documents SET doc = jsonb_set(doc, '{format}', '99') WHERE kind = $1`,
		"damaged events": `UPDATE documents SET doc = jsonb_set(doc, '{events}', '"H4sIAAAAAAAA/wEAAP//AAAAAAAAAAA="') WHERE kind = $1`,
		"another hash":   `UPDATE documents SET doc = jsonb_set(doc, '{hash}', '"00"') WHERE kind = $1`,
	} {
		if _, err := home.DB.ExecIdem(t.Context(), change, record.KindLogSnapshot); err != nil {
			t.Fatal(err)
		}
		got, err := coldHome(t, home).Events(req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sameEvents(t, got, want)
		// Put it back for the next kind of damage.
		web := home.WithEventCache().WithSnapshotEvery(snapshotEvery)
		web.ForgetEvents(req)
		if _, err := home.DB.ExecIdem(t.Context(), `DELETE FROM documents WHERE kind = $1`, record.KindLogSnapshot); err != nil {
			t.Fatal(err)
		}
		if _, err := web.Events(req); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAColdVerifyTrustsTheSnapshotsPrefixAndChecksTheRest(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	a, err := home.Evidence(req, "u1", "engineer", "out.txt", []byte("one"))
	if err != nil {
		t.Fatal(err)
	}
	appendInputs(t, home, 0, 38)
	web := home.WithEventCache().WithSnapshotEvery(snapshotEvery)
	if _, err := web.Events(req); err != nil {
		t.Fatal(err)
	}
	if p := web.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	appendInputs(t, home, 38, 40)

	cold := coldHome(t, home)
	b := cold.DB.Bytes()
	if p := cold.Verify(req); len(p) > 0 {
		t.Fatalf("a cold verify from the snapshot: %v", p)
	}
	wholeLog := int64(40 * len(padding))
	if read := cold.DB.Bytes() - b; read > wholeLog/3 {
		t.Fatalf("a cold verify read %d bytes of a log of %d", read, wholeLog)
	}

	// An event after the snapshot that was edited is found.
	rows, err := home.DB.ReadEvents(t.Context(), record.RequestStream(req), 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := make([][]byte, len(rows))
	for i, r := range rows {
		lines[i] = r.Line
	}
	lines[len(lines)-1] = []byte(strings.Replace(string(lines[len(lines)-1]), `"i":39`, `"i":99`, 1))
	dbtest.RewriteEvents(t, home.DB, record.RequestStream(req), lines)
	if p := coldHome(t, home).Verify(req); len(p) == 0 || !strings.Contains(strings.Join(p, "; "), "was edited") {
		t.Fatalf("a cold verify after the last event was edited: %v", p)
	}

	// A file the verified prefix points at that was replaced is found, because the files are not the ones the
	// snapshot was verified against.
	lines[len(lines)-1] = rows[len(rows)-1].Line
	dbtest.RewriteEvents(t, home.DB, record.RequestStream(req), lines)
	if _, err := home.Blob(req, a.Path, []byte("forged")); err != nil {
		t.Fatal(err)
	}
	if p := coldHome(t, home).Verify(req); len(p) != 1 || !strings.Contains(p[0], "was changed") {
		t.Fatalf("a cold verify after a file was replaced: %v", p)
	}
}

func TestColdReportsAndDecisionsComeFromTheirSnapshotAndEqualTheFiles(t *testing.T) {
	t.Parallel()
	home := newHome(t)
	const n = 25
	for i := range n {
		_, err := home.WriteReport(record.RoleReport{Role: "qc", Step: fmt.Sprintf("s%d", i), Request: req, Lane: "a",
			Verdict: record.Pass, Did: []string{padding}, Next: "y"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := home.WriteDecision(record.Decision{Request: req, Kind: "k", Question: "q", Choice: "c", Reason: "r", By: "b", DecidedForYou: i%4 == 0}); err != nil {
			t.Fatal(err)
		}
	}
	web := home.WithEventCache().WithSnapshotEvery(snapshotEvery)
	if _, err := web.Reports(req); err != nil {
		t.Fatal(err)
	}
	if _, err := web.Decisions(req); err != nil {
		t.Fatal(err)
	}
	if _, err := home.DB.GetDoc(t.Context(), record.KindLogBlobs, req+"/"+record.EvRoleReport); err != nil {
		t.Fatalf("no report snapshot stored: %v", err)
	}
	wantReports, err := home.Reports(req)
	if err != nil {
		t.Fatal(err)
	}
	wantDecisions, err := home.Decisions(req)
	if err != nil {
		t.Fatal(err)
	}

	cold := coldHome(t, home)
	// Without the files table to read the reports from, only the snapshot can answer.
	if _, err := home.DB.ExecIdem(t.Context(), `DELETE FROM blob_chunks`); err != nil {
		t.Fatal(err)
	}
	gotReports, err := cold.Reports(req)
	if err != nil {
		t.Fatalf("a cold reader could not read the reports from the snapshot: %v", err)
	}
	if !reflect.DeepEqual(gotReports, wantReports) {
		t.Fatal("reports from the snapshot differ from the files'")
	}
	if got, err := cold.Decisions(req); err != nil || !reflect.DeepEqual(got, wantDecisions) {
		t.Fatalf("decisions from the snapshot differ from the files': %v", err)
	}

	// A snapshot whose bytes are not the blob an event names is not believed: the reader falls back to the files
	// (which are gone here, so it reports the damage rather than showing other bytes).
	if _, err := home.DB.ExecIdem(t.Context(), `UPDATE documents SET doc = jsonb_set(doc, '{data}', '"H4sIAAAAAAAA/wEAAP//AAAAAAAAAAA="') WHERE kind = $1`, record.KindLogBlobs); err != nil {
		t.Fatal(err)
	}
	if _, err := coldHome(t, home).Reports(req); err == nil {
		t.Fatal("reports were served from a damaged snapshot")
	}
}

func TestAVerificationOlderThanAPeriodIsRedoneOnceAndTheNewTimeIsStored(t *testing.T) {
	home := newHome(t)
	appendInputs(t, home, 0, 39)
	web := home.WithEventCache().WithSnapshotEvery(snapshotEvery)
	if _, err := web.Events(req); err != nil {
		t.Fatal(err)
	}
	if p := web.Verify(req); len(p) > 0 {
		t.Fatalf("verify: %v", p)
	}
	wholeLog := int64(40 * len(padding))

	age := func(by string) {
		t.Helper()
		if _, err := home.DB.Exec(t.Context(), `UPDATE documents SET doc = jsonb_set(doc, '{verified,at}', to_jsonb(extract(epoch FROM now() - $3::interval)::bigint)) WHERE kind = $1 AND key = $2`,
			record.KindLogSnapshot, req, by); err != nil {
			t.Fatal(err)
		}
	}
	coldVerifyBytes := func() int64 {
		t.Helper()
		cold := coldHome(t, home)
		b := cold.DB.Bytes()
		if p := cold.Verify(req); len(p) > 0 {
			t.Fatalf("cold verify: %v", p)
		}
		return cold.DB.Bytes() - b
	}

	age("1 hour")
	if read := coldVerifyBytes(); read > wholeLog/3 {
		t.Fatalf("a verification an hour old was redone: %d bytes read of a log of %d", read, wholeLog)
	}

	age("25 hours")
	if read := coldVerifyBytes(); read < wholeLog/2 {
		t.Fatalf("a verification a day old was trusted: only %d bytes read of a log of %d", read, wholeLog)
	}
	if read := coldVerifyBytes(); read > wholeLog/3 {
		t.Fatalf("the redone verification was not stored: the next cold reader read %d bytes of a log of %d", read, wholeLog)
	}
}
