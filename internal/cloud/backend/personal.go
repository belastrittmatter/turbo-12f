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

// GrantTTL is how long a worker run's credential reference lives: a workflow run is at most six hours.
const GrantTTL = 7 * time.Hour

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

func (b *Backend) userClient(ctx context.Context, home record.Home, who string) (*ghapi.Client, error) {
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

func (b *Backend) personal(c *ghapi.Client) bool { return c != nil && c != b.Client }

func (b *Backend) readClient(ctx context.Context, home record.Home, repoSlug string) *ghapi.Client {
	if cp, ok, err := home.FindProjectByRepo(repoSlug); err == nil && ok && cp.ConnectedBy != "" {
		if c, err := b.userClient(ctx, home, person(home, cp.ConnectedBy, "")); err == nil {
			return c
		}
	}
	return b.Client
}

func (b *Backend) askRoute(home record.Home, by string, agent *project.RoleModel) (llm.Config, bool) {
	cfg := b.llmConfig(agent)
	who := person(home, by, "")
	if who == "" && connections.SharedAllowed() {
		return cfg, b.useWorkerForAsk(agent)
	}
	// A named person's ask never answers from the factory's own model key: it goes to the worker, which runs it on
	// the person's own agy or omp connection, or direct on their own Anthropic key.
	if strings.EqualFold(strings.TrimSpace(b.AskMode), "worker") || resolveAskHarness(agent) == "agy" || who == "" {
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
