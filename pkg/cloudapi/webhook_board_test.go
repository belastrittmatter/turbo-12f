package cloudapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/db/dbtest"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type noGitHub struct{}

func (noGitHub) CreateIssue(context.Context, string, board.IssueInput) (board.GHIssue, error) {
	return board.GHIssue{}, errors.New("not used")
}

func (noGitHub) UpdateIssue(context.Context, string, int, board.IssueInput) (board.GHIssue, error) {
	return board.GHIssue{}, errors.New("not used")
}

func (noGitHub) ListChanged(context.Context, string, board.ListQuery) (board.ListPage, error) {
	return board.ListPage{}, nil
}

func (noGitHub) PullRequest(context.Context, string, int) (board.GHPull, error) {
	return board.GHPull{}, errors.New("not used")
}

func (noGitHub) Checks(context.Context, string, string) (board.GHChecks, error) {
	return board.GHChecks{}, nil
}

func (noGitHub) PullComments(context.Context, string, int, time.Time) ([]board.GHComment, error) {
	return nil, nil
}

func (noGitHub) CommentIssue(context.Context, string, int, string) error {
	return nil
}

func TestWebhookAppliesBoardEventsWithoutASession(t *testing.T) {
	const secret = "top-secret-webhook-key"
	h, err := record.Open(dbtest.New(t), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := h.RegisterProject(record.ConnectedProject{Name: "shop", RepoDir: t.TempDir(), Repository: "acme/shop", DefaultBranch: "main", StagingBranch: "staging"}); err != nil {
		t.Fatal(err)
	}
	svc := board.NewService(h.DB, noGitHub{})
	c := &cloudRuntime{server: &ui.Server{Home: h, Board: svc}, webhookSecret: secret}

	send := func(event, body, sig string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/github/webhook", strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-Hub-Signature-256", sig)
		rec := httptest.NewRecorder()
		c.handleGitHubWebhook(rec, req)
		return rec.Code, rec.Body.String()
	}
	issue := `{"action":"opened","repository":{"full_name":"acme/shop"},"issue":{"number":3,"node_id":"I_3","title":"Cart loses items","body":"Steps...","state":"open","html_url":"https://github.com/acme/shop/issues/3","updated_at":"2026-11-28T10:00:00Z","labels":[{"name":"bug"}],"assignees":[]}}`

	if code, _ := send("issues", issue, "sha256=00"); code != http.StatusUnauthorized {
		t.Fatalf("a delivery with a bad signature: %d", code)
	}
	code, out := send("issues", issue, signWebhook(secret, []byte(issue)))
	if code != http.StatusOK || !strings.Contains(out, `"imported":1`) {
		t.Fatalf("issues event: %d %s", code, out)
	}
	cards, err := svc.Store.List(context.Background(), "shop")
	if err != nil || len(cards) != 1 || cards[0].Title != "Cart loses items" || cards[0].Column != board.Backlog || cards[0].GitHub == nil || cards[0].GitHub.Number != 3 {
		t.Fatalf("the webhook must put the issue in Backlog: %+v %v", cards, err)
	}
	code, out = send("issues", issue, signWebhook(secret, []byte(issue)))
	if cards, _ = svc.Store.List(context.Background(), "shop"); code != http.StatusOK || len(cards) != 1 || !strings.Contains(out, `"imported":0`) {
		t.Fatalf("a redelivery must not duplicate the card: %d %s %d", code, out, len(cards))
	}
	other := strings.ReplaceAll(issue, "acme/shop", "acme/else")
	if code, out = send("issues", other, signWebhook(secret, []byte(other))); code != http.StatusOK || !strings.Contains(out, "ignored") {
		t.Fatalf("a repository no project owns: %d %s", code, out)
	}
	if code, out = send("push", `{}`, signWebhook(secret, []byte(`{}`))); code != http.StatusOK || !strings.Contains(out, "ignored") {
		t.Fatalf("push: %d %s", code, out)
	}
}
