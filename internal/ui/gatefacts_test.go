package ui

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func cloudGateConversation(t *testing.T, home record.Home, id, github string, merged, delivered bool) {
	t.Helper()
	if _, err := home.Create(id, map[string]any{"title": id}); err != nil {
		t.Fatal(err)
	}
	evs := []record.Event{{Type: record.EvProjectBound, Detail: map[string]any{"github": github, "change": "c-1"}}}
	// Padding makes a log far bigger than its facts, so a read of it shows in the bytes.
	for range 30 {
		evs = append(evs, record.Event{Type: record.EvInput, Detail: map[string]any{"text": strings.Repeat("lorem ipsum dolor sit amet ", 150)}})
	}
	if merged {
		evs = append(evs, record.Event{Type: record.EvStepDone, Lane: "t1", Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}})
		evs = append(evs, record.Event{Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}})
	}
	if delivered {
		evs = append(evs, record.Event{Type: record.EvDelivered})
	}
	for _, e := range evs {
		if _, err := home.Append(id, e); err != nil {
			t.Fatal(err)
		}
	}
}

func coldCloudServer(t *testing.T, home record.Home) *Server {
	t.Helper()
	c, err := home.DB.WithSchema(home.DB.Schema())
	if err != nil {
		t.Fatal(err)
	}
	h, err := record.Open(c, home.Dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Home: h.WithEventCache().WithSnapshotEvery(10), Access: access.Open(c), BaseURL: "https://t12.example.com", Cloud: &capturingCloudBackend{stagingTree: "tree-1"}, Log: &strings.Builder{}}
	t.Cleanup(s.Close)
	return s
}

func carriedIDs(t *testing.T, s *Server, id string) []string {
	t.Helper()
	_, carried, _, err := s.releaseGateFor(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range carried {
		ids = append(ids, c.Request)
	}
	return ids
}

// The cloud gate asks each conversation three small questions; a conversation whose log has not moved is not read again,
// by a server that has just started or by one that has run for a while, and the answer is the one the logs give.
func TestTheCloudGateReadsOnlyTheConversationThatMoved(t *testing.T) {
	home := recordtest.New(t)
	cloudGateConversation(t, home, "r-20261201-100000-0001", "acme/site", true, false)
	cloudGateConversation(t, home, "r-20261201-100000-0002", "acme/site", true, true)
	cloudGateConversation(t, home, "r-20261201-100000-0003", "acme/other", true, false)
	cloudGateConversation(t, home, "r-20261201-100000-0004", "acme/site", false, false)
	cloudGateConversation(t, home, "r-20261201-100000-0005", "acme/site", true, false)
	want := []string{"r-20261201-100000-0001", "r-20261201-100000-0005"}

	first := coldCloudServer(t, home)
	if got := carriedIDs(t, first, "r-20261201-100000-0004"); !reflect.DeepEqual(got, want) {
		t.Fatalf("carried %v, want %v", got, want)
	}

	// A server that starts now reads the stored facts, not the logs.
	logBytes := int64(5 * 30 * 4000)
	cold := coldCloudServer(t, home)
	before := cold.Home.DB.Bytes()
	if got := carriedIDs(t, cold, "r-20261201-100000-0004"); !reflect.DeepEqual(got, want) {
		t.Fatalf("cold: carried %v, want %v", got, want)
	}
	t.Logf("cold gate: %d bytes (logs %d)", cold.Home.DB.Bytes()-before, logBytes)
	if read := cold.Home.DB.Bytes() - before; read > logBytes/4 {
		t.Fatalf("a cold gate read %d bytes with every log %d bytes long", read, logBytes)
	}

	// One conversation appends an event: only it is read again, and the answer follows.
	if _, err := home.Append("r-20261201-100000-0004", record.Event{Type: record.EvStepDone, Step: orchestrator.Merge, Detail: map[string]any{"by": "orchestrator"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.Append("r-20261201-100000-0001", record.Event{Type: record.EvDelivered}); err != nil {
		t.Fatal(err)
	}
	moved := coldCloudServer(t, home)
	before = moved.Home.DB.Bytes()
	if got := carriedIDs(t, moved, "r-20261201-100000-0004"); !reflect.DeepEqual(got, []string{"r-20261201-100000-0004", "r-20261201-100000-0005"}) {
		t.Fatalf("after the log moved: carried %v", got)
	}
	// Only the two conversations that moved were read, from their snapshot-less logs: a share of the whole.
	t.Logf("gate after two conversations moved: %d bytes", moved.Home.DB.Bytes()-before)
	if read := moved.Home.DB.Bytes() - before; read > logBytes*3/5 {
		t.Fatalf("a gate after two conversations moved read %d bytes with every log %d bytes long", read, logBytes)
	}
}
