package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// credentialsInput is the workflow input naming the person a run is for: a random per-run reference, no secret.
// The worker resolves it from the database, where the person's connections are sealed.
const credentialsEnv = "T12_INPUT_CREDENTIALS"

// deployAction is the one action that reads the person's Cloudflare and Vercel connections.
const deployAction = "release-merge"

// resolveCredentials gives this run the credentials of the person who asked for it: their GitHub token (refreshed
// when it nears expiry), and their agy, omp and Claude sign-ins in a credential home. The factory's own credentials
// stay in the environment only when the Operator turned T12_SHARED_CREDENTIALS on. The process environment is
// rewritten, so everything the worker starts afterwards (git, t12, the harnesses) sees the person's, not the
// workflow's.
func (c *workerConfig) resolveCredentials(ctx context.Context, home record.Home, masks io.Writer) error {
	shared := connections.SharedAllowed()
	ref := strings.TrimSpace(os.Getenv(credentialsEnv))
	store := connections.Open(home)
	creds := connections.Credentials{Fields: map[string]map[string]string{}}
	if ref != "" {
		email, ok, err := store.Redeem(ref)
		if err != nil {
			return fmt.Errorf("credentials: %w", err)
		}
		if !ok {
			return errors.New("this run's credential reference has expired; start the action again")
		}
		shared = store.SharedFor(email)
		app := connections.GitHubAppFromEnv(os.Getenv)
		// The person's hosting accounts are for the release's production step only: no other action, and no agent it
		// starts, ever holds them.
		var withhold []string
		if c.Action != deployAction {
			withhold = connections.DeployKinds
		}
		if creds, err = store.Resolve(ctx, email, app, withhold...); err != nil {
			return fmt.Errorf("credentials: %w", err)
		}
	} else if !shared {
		return errors.New("this run names no person to run for and shared factory credentials are off (T12_SHARED_CREDENTIALS); start it from the app")
	}
	if ref != "" && c.Action != "try-publish" {
		harness := project.HostRoleModel().Harness
		if rm, ok := c.agentSetting(); ok {
			harness = rm.Harness
		}
		if err := creds.NeedHarness(shared, harness); err != nil {
			return err
		}
		if c.Repository != "" && !creds.Has(connections.GitHub) && !shared {
			if creds.Expired {
				return errors.New("your GitHub sign-in expired: sign in with GitHub again under Your connections")
			}
			return &connections.NotConnectedError{Kind: connections.GitHub}
		}
	}
	for _, v := range creds.Secrets() {
		// GitHub Actions masks one line per command.
		fmt.Fprintf(masks, "::add-mask::%s\n", v)
	}
	realHome := credhome.Dir()
	re, err := creds.Prepare(filepath.Join(c.HomeDir, "credentials"), shared, realHome, omprpc.HostProfile())
	if err != nil {
		return err
	}
	for _, name := range re.Drop {
		_ = os.Unsetenv(name)
	}
	for _, kv := range re.Set {
		if k, v, ok := strings.Cut(kv, "="); ok {
			_ = os.Setenv(k, v)
		}
	}
	c.Token = strings.TrimSpace(os.Getenv("GITHUB_TOKEN"))
	c.SharedToken = true
	if creds.Has(connections.GitHub) {
		c.Token = creds.Get(connections.GitHub, connections.FieldAccessToken)
		c.SharedToken = false
	}
	c.Person = creds.Email
	return nil
}
