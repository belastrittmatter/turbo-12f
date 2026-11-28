package decisions

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestFormatAndParseMetadataAndResolveReply(t *testing.T) {
	t.Parallel()
	meta := Metadata{RequestID: "r-20261128-01", Lane: "t1", Step: "analyze", QuestionSeq: 7}
	title, body := FormatIssue(meta, "Checkout flow", "analyzer", "How should guest checkout handle receipts?", []string{
		"Send email receipt only",
		"Show downloadable PDF receipt",
		"Skip receipt for guests",
	}, "Option A keeps the flow simple")

	if !strings.HasPrefix(title, "[Need Decision] ") || !strings.Contains(title, "Checkout flow") {
		t.Fatalf("unexpected title: %q", title)
	}
	for _, want := range []string{
		"- **Option A:** Send email receipt only",
		"- **Option B:** Show downloadable PDF receipt",
		"- **Option C:** Skip receipt for guests",
		"**Recommended:** Option A keeps the flow simple",
		"<!-- t12-decision: request=r-20261128-01 lane=t1 step=analyze seq=7 -->",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("body missing %q:\n%s", want, body)
		}
	}

	gotMeta, ok := ParseMetadata(body)
	if !ok || gotMeta != meta {
		t.Fatalf("ParseMetadata = %+v, ok=%v (want %+v)", gotMeta, ok, meta)
	}

	if got := ResolveReply(body, "option b"); got != "Option B: Show downloadable PDF receipt" {
		t.Fatalf("ResolveReply(option b) = %q", got)
	}
	if got := ResolveReply(body, "A - also include order ID"); got != "Option A: Send email receipt only\nAdditional context: also include order ID" {
		t.Fatalf("ResolveReply(A + note) = %q", got)
	}
	if got := ResolveReply(body, "Let's defer receipts until sprint 2"); got != "Let's defer receipts until sprint 2" {
		t.Fatalf("ResolveReply(custom) = %q", got)
	}
}

func TestIsHumanReplyAndParseAssignees(t *testing.T) {
	t.Parallel()
	if IsHumanReply("t12-bot", "User", BotMarker+"\nRecorded decision") {
		t.Fatal("expected bot marker comment ignored")
	}
	if IsHumanReply("github-actions[bot]", "Bot", "Option A") {
		t.Fatal("expected bot author ignored")
	}
	if IsHumanReply("alice", "User", "   ") {
		t.Fatal("expected empty comment ignored")
	}
	if !IsHumanReply("ba-lead", "User", "Option A") {
		t.Fatal("expected human reply accepted")
	}

	got := ParseAssignees("@alice, bob @alice\ncarol")
	if !slices.Equal(got, []string{"alice", "bob", "carol"}) {
		t.Fatalf("ParseAssignees = %v", got)
	}
}

func TestPendingQuestionsAndOpenDecisionIssuesLifecycle(t *testing.T) {
	t.Parallel()
	events := []record.Event{
		{Seq: 1, Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1", "title": "Auth"}},
		{Seq: 2, Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t2", "title": "Billing"}},
		{Seq: 3, Lane: "t1", Role: "analyzer", Step: "analyze", Type: record.EvQuestion, Detail: map[string]any{
			"question":    "OAuth or magic links?",
			"options":     []any{"OAuth", "Magic links"},
			"recommended": "Option A",
		}},
		{Seq: 4, Lane: "t2", Role: "engineer", Step: "engineer", Type: record.EvQuestion, Detail: map[string]any{
			"question": "Stripe or Paddle?",
		}},
		{Seq: 5, Lane: "t2", Step: "engineer", Type: record.EvAnswer, Detail: map[string]any{"text": "Stripe"}},
	}

	pending := PendingQuestions("r-1", events)
	if len(pending) != 1 || pending[0].Lane != "t1" || pending[0].QuestionSeq != 3 || len(pending[0].Options) != 2 {
		t.Fatalf("PendingQuestions = %+v", pending)
	}

	events = append(events, record.Event{
		Seq:  6,
		Lane: "t1",
		Step: "analyze",
		Type: EvDecisionIssueOpened,
		Detail: map[string]any{
			"repo":         "acme/app",
			"number":       float64(42),
			"ref":          "acme/app#42",
			"url":          "https://github.com/acme/app/issues/42",
			"question_seq": float64(3),
		},
	})

	if p2 := PendingQuestions("r-1", events); len(p2) != 0 {
		t.Fatalf("expected 0 pending after issue opened, got %+v", p2)
	}
	open := OpenDecisionIssues("r-1", events)
	if len(open) != 1 || open[0].Number != 42 || open[0].Lane != "t1" {
		t.Fatalf("OpenDecisionIssues = %+v", open)
	}

	events = append(events, record.Event{
		Seq:  7,
		Lane: "t1",
		Step: "analyze",
		Type: EvDecisionIssueResolved,
		Detail: map[string]any{
			"ref":          "acme/app#42",
			"number":       float64(42),
			"question_seq": float64(3),
		},
	})
	if open2 := OpenDecisionIssues("r-1", events); len(open2) != 0 {
		t.Fatalf("expected 0 open issues after resolved, got %+v", open2)
	}
}
