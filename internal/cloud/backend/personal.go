package backend

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/llm"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// Runs and GitHub writes use the credentials of the person who asked: their GitHub App token for repositories,
// issues and pull requests, their omp Anthropic key for direct turns, and for worker runs a Grant the worker resolves from
// the database. The factory's own GITHUB_TOKEN dispatches the worker workflow and nothing else, unless the Operator
// turned T12_SHARED_CREDENTIALS on.

// GrantTTL is how long a worker run's credential reference lives: a workflow run is at most six hours.
const GrantTTL = 7 * time.Hour

// person is the account email a request acts for: the actor when it is an email, else (an observer, a webhook) the
// person who opened the conversation.
func person(home record.Home, actor, reqID string) string {
	if strings.Contains(actor, "@") && !strings.Contains(actor, ":") {
		return strings.ToLower(strings.TrimSpace(actor))
	}
	if reqID == "" {
		return ""
	}
	res, err := home.DB.Query(context.Background(), `SELECT created_by FROM conversations WHERE request_id = $1`, reqID)
	if err != nil || res.Len() == 0 {
		return ""
	}
	var by string
	if res.Row(0).Scan(&by) != nil || !strings.Contains(by, "@") {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(by))
}

// userClient is a GitHub client acting as the person: their own token, refreshed when it nears expiry. A person who
// has not connected GitHub (or whose sign-in expired) gets an error saying so, unless shared factory credentials
// are on, which then fall back to the factory's token.
func (b *Backend) userClient(ctx context.Context, home record.Home, who string) (*ghapi.Client, error) {
	// The factory's own token stands in only for an Operator (and only with the Operator's opt-in).
	shared := connections.SharedAllowed()
	if who != "" {
		shared = connections.Open(home).SharedFor(who)
		tok, err := connections.Open(home).GitHubToken(ctx, who, b.GitHubApp)
		switch {
		case err == nil:
			c := &ghapi.Client{Token: tok}
			if b.Client != nil {
				c.BaseURL, c.HTTP = b.Client.BaseURL, b.Client.HTTP
			}
			return c, nil
		case errors.Is(err, connections.ErrReconnect):
			if !shared {
				return nil, errors.New("your GitHub sign-in expired: sign in with GitHub again under Your connections")
			}
		case errors.Is(err, connections.ErrNotConnected):
		default:
			return nil, err
		}
	}
	if shared && b.Client != nil {
		return b.Client, nil
	}
	if who == "" {
		return nil, errors.New("this action has no person to act for; start it from your own account")
	}
	return nil, &connections.NotConnectedError{Kind: connections.GitHub}
}

// personal reports whether c is a person's own client rather than the factory's.
func (b *Backend) personal(c *ghapi.Client) bool { return c != nil && c != b.Client }

// readClient is the client for reading a project's repository: the token of the person who connected the project,
// else the factory's. Reading never fails for want of a connection.
func (b *Backend) readClient(ctx context.Context, home record.Home, repoSlug string) *ghapi.Client {
	if cp, ok, err := home.FindProjectByRepo(repoSlug); err == nil && ok && cp.ConnectedBy != "" {
		if c, err := b.userClient(ctx, home, person(home, cp.ConnectedBy, "")); err == nil {
			return c
		}
	}
	return b.Client
}

// askRoute decides how a conversation turn runs and with what key. With the Operator's shared credentials on it is
// the factory's old decision. Otherwise a turn runs directly only on the Anthropic key of the person's own omp connection; anything else
// (agy, a person without an Anthropic key) runs on the worker, which uses their own sign-ins.
func (b *Backend) askRoute(home record.Home, by string, agent *project.RoleModel) (llm.Config, bool) {
	cfg := b.llmConfig(agent)
	if connections.Open(home).SharedFor(person(home, by, "")) || (connections.SharedAllowed() && person(home, by, "") == "") {
		return cfg, b.useWorkerForAsk(agent)
	}
	if strings.EqualFold(strings.TrimSpace(b.AskMode), "worker") || resolveAskHarness(agent) == "agy" {
		return cfg, true
	}
	who := person(home, by, "")
	if who == "" {
		return cfg, true
	}
	creds, err := connections.Open(home).Load(who)
	if err != nil || creds.Get(connections.Omp, connections.FieldAnthropicKey) == "" {
		return cfg, true
	}
	cfg.Provider = "anthropic"
	cfg.APIKey = creds.Get(connections.Omp, connections.FieldAnthropicKey)
	return llm.ResolveConfig(cfg), false
}
