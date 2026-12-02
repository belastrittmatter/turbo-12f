package devops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/hosting"
)

// NoAccountAdvice is what production says when the person connected no hosting account. Production stays a dry run;
// the way forward is a connection of their own, or the factory's free test site.
const NoAccountAdvice = "Nothing is connected to deploy to: production stays a dry run. Connect your own Cloudflare or Vercel account under Your connections to deploy for real, or use \"Try it online for 2 hours\" for a free test site."

// Account is a hosting account a production deploy may use. The zero value is "none".
type Account struct {
	Cloudflare CloudflareAccount
	Vercel     VercelAccount
}

// CloudflareAccount is the person's Cloudflare API token and account id.
type CloudflareAccount struct{ Token, ID string }

// VercelAccount is the person's Vercel token and, for a team, its slug or id.
type VercelAccount struct{ Token, Team string }

// AccountFromEnv reads the accounts the run environment holds (connections.Credentials.Prepare puts the person's
// there for a release's production step).
func AccountFromEnv(getenv func(string) string) Account {
	var a Account
	if tok, id := strings.TrimSpace(getenv(hosting.CloudflareTokenEnv)), strings.TrimSpace(getenv(hosting.CloudflareAccountEnv)); tok != "" && id != "" {
		a.Cloudflare = CloudflareAccount{Token: tok, ID: id}
	}
	if tok := strings.TrimSpace(getenv(hosting.VercelTokenEnv)); tok != "" {
		a.Vercel = VercelAccount{Token: tok, Team: strings.TrimSpace(getenv(hosting.VercelTeamEnv))}
	}
	return a
}

// Connected says whether any account is held.
func (a Account) Connected() bool { return a.Cloudflare.Token != "" || a.Vercel.Token != "" }

// Names says where production would go, for a gate or a report: "your Cloudflare account", "your Vercel account".
func (a Account) Names() string {
	var out []string
	if a.Cloudflare.Token != "" {
		out = append(out, "your Cloudflare account")
	}
	if a.Vercel.Token != "" {
		out = append(out, "your Vercel account")
	}
	return strings.Join(out, " or ")
}

// Deployer is the deployer for these accounts: the real one when any is connected, the dry run when none is. repoDir
// is the project's repository, which holds the files the deploy needs besides the built output (the wrangler
// configuration and the D1 migrations).
func (a Account) Deployer(project, repoDir string) Deployer {
	if !a.Connected() {
		return DryRunOnly{}
	}
	return &AccountDeployer{Account: a, Project: project, RepoDir: repoDir}
}

// repoReader reads a project's files at a commit through the offline git.
type repoReader struct{ dir string }

func (r repoReader) FileAt(commit, path string) ([]byte, error) {
	return gitio.Exec.FileAt(r.dir, commit, path)
}
func (r repoReader) Files(commit, prefix string) ([]string, error) {
	return gitio.Exec.Files(r.dir, commit, prefix)
}

// AccountDeployer puts a project on the person's own hosting account: Cloudflare (wrangler deploys the Worker with its
// assets, after the D1 migrations) when it is connected, else Vercel (the static files, through the REST API). A
// project that needs its Worker is deployed to Cloudflare only: Vercel serves static files. Name, Healthy and URL
// describe the last Deploy.
type AccountDeployer struct {
	Account Account
	Project string
	RepoDir string

	// Ops makes the provider calls; nil is hosting.Adapter, which runs them in t12-adapter (a test passes fakes).
	Ops hosting.Ops

	provider string
	url      string
}

// ErrNeedsCloudflare says the project needs its Worker and only Vercel is connected.
var ErrNeedsCloudflare = errors.New("needs its own Cloudflare account")

func (d *AccountDeployer) Name() string {
	switch d.provider {
	case "cloudflare":
		return "Cloudflare Workers (your account)"
	case "vercel":
		return "Vercel (your account)"
	}
	return "your hosting account"
}

// URL is where the last deploy went live.
func (d *AccountDeployer) URL() string { return d.url }

// pick chooses the provider for the project at tree (a commit or tree id: the artifact's own tree always exists in
// the repository, where the commit that built it may have been rewritten).
func (d *AccountDeployer) pick(tree string) (string, hosting.Project, error) {
	info, err := hosting.Inspect(gitio.Tree{Dir: d.RepoDir}, tree)
	if err != nil {
		return "", info, fmt.Errorf("reading the project's deploy configuration: %w", err)
	}
	switch {
	case d.Account.Cloudflare.Token != "":
		return "cloudflare", info, nil
	case d.Account.Vercel.Token != "" && info.NeedsServer:
		return "", info, fmt.Errorf("%w: %s, and Vercel serves static pages only. Connect your own Cloudflare account under Your connections to deploy it", ErrNeedsCloudflare, info.Why)
	case d.Account.Vercel.Token != "":
		return "vercel", info, nil
	}
	return "", info, errors.New("no hosting account is connected")
}

// Preflight says, before anything is built or uploaded, whether the connected accounts can serve the artifact.
func (d *AccountDeployer) Preflight(a Artifact) error {
	_, _, err := d.pick(a.Tree)
	return err
}

func (d *AccountDeployer) Deploy(_ string, a Artifact) (string, error) {
	if a.Dir == "" {
		return "", errors.New("the built files of this tree are not on this host")
	}
	provider, info, err := d.pick(a.Tree)
	if err != nil {
		return "", err
	}
	d.provider, d.url = provider, ""
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	switch provider {
	case "cloudflare":
		name := hosting.ProjectName(d.Project)
		if info.Config != nil && info.Config.Name() != "" {
			name = info.Config.Name()
		}
		r, err := d.ops().DeployCloudflare(ctx, hosting.CloudflareAccount{Token: d.Account.Cloudflare.Token, Account: d.Account.Cloudflare.ID},
			hosting.CloudflareDeploy{Name: name, Dist: a.Dir, Project: info})
		if err != nil {
			return "", err
		}
		d.url = r.URL
		return fmt.Sprintf("Deployed %s to Cloudflare Workers: %s", name, r.URL), nil
	default:
		dir := a.Dir
		rel, ok := hosting.StaticDir(info.Config, func(rel string) bool {
			_, err := os.Stat(filepath.Join(a.Dir, filepath.FromSlash(rel)))
			return err == nil
		})
		if !ok {
			return "", errors.New("the build left no index.html to serve")
		}
		if rel != "." {
			dir = filepath.Join(a.Dir, filepath.FromSlash(rel))
		}
		r, err := d.ops().DeployVercel(ctx, hosting.VercelAccount{Token: d.Account.Vercel.Token, Team: d.Account.Vercel.Team},
			hosting.VercelDeploy{Project: d.Project, Dir: dir, Production: true})
		if err != nil {
			return "", err
		}
		d.url = r.URL
		out := fmt.Sprintf("Deployed %s to Vercel: %s", r.Project, r.URL)
		if r.Note != "" {
			out += " (" + r.Note + ")"
		}
		return out, nil
	}
}

// Healthy asks the new site's front page, as many times as a new address needs to start answering.
func (d *AccountDeployer) Healthy(string) error {
	if d.url == "" {
		return errors.New("nothing was deployed, so there is no address to check")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	return d.ops().CheckHealth(ctx, d.url)
}

func (d *AccountDeployer) ops() hosting.Ops {
	if d.Ops == nil {
		return hosting.Adapter{}
	}
	return d.Ops
}

// ProductionLine is the one sentence a release gate, a pull request and the release page say about where production
// goes, for the accounts this run holds.
func ProductionLine(a Account) string {
	return ProductionLineFor(a.Cloudflare.Token != "", a.Vercel.Token != "")
}

// ProductionLineFor is ProductionLine (a sentence without its full stop, for the line to end as it likes) for a person known only by which accounts they connected.
func ProductionLineFor(cloudflare, vercel bool) string {
	var names []string
	if cloudflare {
		names = append(names, "your Cloudflare account")
	}
	if vercel {
		names = append(names, "your Vercel account")
	}
	if len(names) > 0 {
		return "a merge deploys to " + strings.Join(names, " or ") + ", checks the site answers and rolls back if it does not"
	}
	return "nothing is connected to deploy to, so a merge stays a dry run and production is refused. Connect your own Cloudflare or Vercel account under Your connections to deploy for real, or use the free test site (Try it online for 2 hours)"
}
