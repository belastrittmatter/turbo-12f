package hosting

import (
	"context"
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	core "github.com/huyle-gradion/turbo-12f/internal/hosting"
)

// Direct makes the core.Ops calls over HTTP in this process. `t12-adapter hosting call` serves the core's
// core.Adapter with it; a test points it at fakes.
type Direct struct {
	// CloudflareURL and VercelURL are the APIs' addresses; "" is the providers' own.
	CloudflareURL, VercelURL string
	// Wrangler is how wrangler runs; nil is T12_WRANGLER, else core.DefaultWrangler.
	Wrangler []string
	// Exec runs wrangler; nil is core.OSExec.
	Exec   core.Exec
	Health Health
}

var _ core.Ops = Direct{}

func (d Direct) cloudflare(a core.CloudflareAccount) Cloudflare {
	wrangler := d.Wrangler
	if len(wrangler) == 0 {
		wrangler = core.WranglerFromEnv(os.Getenv)
	}
	return Cloudflare{Token: a.Token, Account: a.Account, BaseURL: d.CloudflareURL, Wrangler: wrangler, Run: d.Exec}
}

func (d Direct) vercel(a core.VercelAccount) Vercel {
	return Vercel{Token: a.Token, Team: a.Team, BaseURL: d.VercelURL}
}

func (d Direct) DeployCloudflare(ctx context.Context, a core.CloudflareAccount, dep core.CloudflareDeploy) (core.CloudflareResult, error) {
	return d.cloudflare(a).Deploy(ctx, dep)
}

func (d Direct) DeployVercel(ctx context.Context, a core.VercelAccount, dep core.VercelDeploy) (core.VercelResult, error) {
	return d.vercel(a).Deploy(ctx, dep)
}

func (d Direct) DeleteWorker(ctx context.Context, a core.CloudflareAccount, name string) error {
	return d.cloudflare(a).DeleteWorker(ctx, name)
}

func (d Direct) DeleteD1ByName(ctx context.Context, a core.CloudflareAccount, name string) error {
	return d.cloudflare(a).DeleteD1ByName(ctx, name)
}

func (d Direct) DeleteVercelProject(ctx context.Context, a core.VercelAccount, name string) error {
	return d.vercel(a).DeleteProject(ctx, name)
}

func (d Direct) CheckHealth(ctx context.Context, siteURL string) error {
	return d.Health.Check(ctx, siteURL)
}

const usage = "usage: t12-adapter hosting call < CALL.json"

// Main is `t12-adapter hosting call`: it reads one core.Adapter call as JSON on stdin and writes the reply on
// stdout. A provider's failure is part of the reply (exit 0); exit 1 means no reply was written.
func Main(args []string, env common.Env) int {
	if len(args) != 1 || args[0] != "call" {
		fmt.Fprintln(env.Stderr, usage)
		return 2
	}
	if err := core.Serve(context.Background(), Direct{}, env.Stdin, env.Stdout); err != nil {
		fmt.Fprintln(env.Stderr, "t12-adapter hosting call:", err)
		return 1
	}
	return 0
}
