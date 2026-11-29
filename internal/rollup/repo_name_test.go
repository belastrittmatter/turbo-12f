package rollup

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func nameEvent(typ, name string) record.Event {
	return record.Event{Type: typ, Detail: map[string]any{"name": name}}
}

func TestRepoNamePrefersTheNameAPersonConfirmed(t *testing.T) {
	events := []record.Event{
		{Type: record.EvInput, Detail: map[string]any{"text": "Build a bakery planner"}},
		nameEvent(record.EvRepoNameSuggested, "bakery-planner"),
	}
	if name, confirmed := RepoName(events); name != "bakery-planner" || confirmed {
		t.Fatalf("suggested only: RepoName = (%q, %v)", name, confirmed)
	}
	events = append(events, nameEvent(record.EvRepoNameConfirmed, "my-bakery"), nameEvent(record.EvRepoNameSuggested, "later-suggestion"))
	if name, confirmed := RepoName(events); name != "my-bakery" || !confirmed {
		t.Fatalf("after the person chose: RepoName = (%q, %v)", name, confirmed)
	}
	if got := FirstInput(events); got != "Build a bakery planner" {
		t.Fatalf("FirstInput = %q", got)
	}
	if name, confirmed := RepoName(nil); name != "" || confirmed {
		t.Fatalf("no events: RepoName = (%q, %v)", name, confirmed)
	}
}
