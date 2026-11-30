package ui

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestReplyTimesMeasuresFromThePersonsMessageToTheDraft(t *testing.T) {
	events := []record.Event{
		{Type: record.EvInput, TS: 1000, Detail: map[string]any{"turn": 1.0}},
		{Type: record.EvQuestion, TS: 1071, Detail: map[string]any{"turn": 1.0}},
		{Type: record.EvSpecWritten, TS: 1072.4, Detail: map[string]any{"turn": 1.0, "draft": true}},
		{Type: record.EvInput, TS: 2000, Detail: map[string]any{"turn": 2.0}},
		{Type: record.EvSpecWritten, TS: 2000.2, Detail: map[string]any{"turn": 2.0, "draft": true}},
		{Type: record.EvSpecWritten, TS: 3000, Detail: map[string]any{"turn": 3.0, "draft": true}},
		{Type: record.EvSpecWritten, TS: 4000, Detail: map[string]any{"change": "c1"}},
	}
	repliedAt, took := replyTimes(events)
	if repliedAt[1] != 1072 || took[1] != 72 {
		t.Fatalf("turn 1: repliedAt=%d took=%d, want 1072 and 72", repliedAt[1], took[1])
	}
	if repliedAt[2] != 2000 || took[2] != 0 {
		t.Fatalf("turn 2 (under a second): repliedAt=%d took=%d, want 2000 and 0", repliedAt[2], took[2])
	}
	if repliedAt[3] != 3000 {
		t.Fatalf("turn 3 without an input still has a time, got %d", repliedAt[3])
	}
	if _, ok := took[3]; ok {
		t.Fatalf("turn 3 has no input, so no duration: %v", took)
	}
	if len(repliedAt) != 3 {
		t.Fatalf("the confirmation's spec-written event is not a reply: %v", repliedAt)
	}
}
