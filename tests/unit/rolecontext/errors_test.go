package rolecontext_test

import (
	"context"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

func TestStartPropagatesCorruptEventsWhenResumingOpenedRequest(t *testing.T) {
	t.Parallel()

	t.Run("resuming opened request preserves issue evidence path", func(t *testing.T) {
		t.Parallel()
		home := newHome(t)
		const reqID = "r-20261126-140000-resume"
		issue := ghissue.Issue{Ref: "acme/shop#7", URL: "https://github.com/acme/shop/issues/7", Title: "Bug", State: "open"}
		if err := rolecontext.Open(home, reqID, request, rolecontext.Options{
			Repository: "acme/shop",
			Issues:     []ghissue.Issue{issue},
		}); err != nil {
			t.Fatal(err)
		}
		h := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
		if _, err := rolecontext.Start(home, reqID, request, rolecontext.Options{
			Repository: "acme/shop",
			Issues:     []ghissue.Issue{issue},
			Session:    h.session,
		}); err != nil {
			t.Fatal(err)
		}
		conv, err := rolecontext.View(home, reqID)
		if err != nil {
			t.Fatal(err)
		}
		if len(conv.Issues) != 1 || conv.Issues[0].Evidence == "" {
			t.Fatalf("expected attached issue to carry recorded evidence path, got %+v", conv.Issues)
		}
	})

	t.Run("a corrupt event errors before state check", func(t *testing.T) {
		t.Parallel()
		home := newHome(t)
		const reqID = "r-20261126-140001-corrupt"
		issue := ghissue.Issue{Ref: "acme/shop#7", URL: "https://github.com/acme/shop/issues/7", Title: "Bug", State: "open"}
		if err := rolecontext.Open(home, reqID, "Fix it", rolecontext.Options{
			Repository: "acme/shop",
			Issues:     []ghissue.Issue{issue},
		}); err != nil {
			t.Fatal(err)
		}
		ctx := context.Background()
		if _, err := home.DB.PutDoc(ctx, rolecontext.StateKind, reqID, map[string]any{"version": 1}, db.Any); err != nil {
			t.Fatal(err)
		}
		head, err := home.DB.EventHead(ctx, record.RequestStream(reqID))
		if err != nil {
			t.Fatal(err)
		}
		corrupt := db.EventRow{Seq: head.Seq + 1, Prev: head.Hash, Hash: "corrupt", Line: []byte(`"not an event"`)}
		if err := home.DB.AppendEvent(ctx, record.RequestStream(reqID), record.Genesis(reqID), corrupt); err != nil {
			t.Fatal(err)
		}
		_, err = rolecontext.Start(home, reqID, "Fix it", rolecontext.Options{
			Repository: "acme/shop",
			Issues:     []ghissue.Issue{issue},
		})
		if err == nil {
			t.Fatal("expected error for corrupt event log, got nil")
		}
		if strings.Contains(err.Error(), "already has a conversation") {
			t.Fatalf("existingIssueEvidencePaths swallowed corrupt event log error and fell through to state check: %v", err)
		}
	})
}
