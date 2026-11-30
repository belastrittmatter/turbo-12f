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

func TestRepoNameIgnoresThePlaceholderSuggestion(t *testing.T) {
	events := []record.Event{nameEvent(record.EvRepoNameSuggested, record.FallbackRepoName)}
	if name, confirmed := RepoName(events); name != "" || confirmed {
		t.Fatalf("placeholder suggestion: RepoName = (%q, %v)", name, confirmed)
	}
	events = append(events, nameEvent(record.EvRepoNameConfirmed, record.FallbackRepoName))
	if name, confirmed := RepoName(events); name != record.FallbackRepoName || !confirmed {
		t.Fatalf("a person may still choose it: RepoName = (%q, %v)", name, confirmed)
	}
}

func TestRepoOwnerIsTheLastOneAPersonChose(t *testing.T) {
	chosen := func(name, owner string) record.Event {
		return record.Event{Type: record.EvRepoNameConfirmed, Detail: map[string]any{"name": name, "owner": owner}}
	}
	if got := RepoOwner([]record.Event{nameEvent(record.EvRepoNameConfirmed, "shop")}); got != "" {
		t.Fatalf("no owner chosen: RepoOwner = %q", got)
	}
	events := []record.Event{chosen("shop", "cone-labs"), chosen("shop", " huyhuyhuy8s ")}
	if got := RepoOwner(events); got != "huyhuyhuy8s" {
		t.Fatalf("RepoOwner = %q, want the last choice", got)
	}
}
