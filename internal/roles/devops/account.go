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
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const NoAccountAdvice = "Nothing is connected to deploy to: production stays a dry run. Connect your own Cloudflare or Vercel account under Your connections to deploy for real, or use \"Try it online for 2 hours\" for a free test site."

type Account struct {
	Cloudflare CloudflareAccount
	Vercel     VercelAccount
	Keys       KeyStore
}

type KeyStore interface {
	Runtime(project, environment string) (map[string]string, []projectenv.Declared, error)
}

func (a Account) WithKeys(k KeyStore) Account {
	a.Keys = k
	return a
}

func DeployerFor(home record.Home, project, repoDir string) Deployer {
	return AccountFromEnv(os.Getenv).WithKeys(projectenv.Open(home)).Deployer(project, repoDir)
}

type CloudflareAccount struct{ Token, ID string }

type VercelAccount struct{ Token, Team string }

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

func (a Account) Connected() bool { return a.Cloudflare.Token != "" || a.Vercel.Token != "" }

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

func (a Account) Deployer(project, repoDir string) Deployer {
	if !a.Connected() {
		return DryRunOnly{}
	}
	return &AccountDeployer{Account: a, Project: project, RepoDir: repoDir}
}

type repoReader struct{ dir string }

func (r repoReader) FileAt(commit, path string) ([]byte, error) {
	return gitio.Exec.FileAt(r.dir, commit, path)
}
func (r repoReader) Files(commit, prefix string) ([]string, error) {
	return gitio.Exec.Files(r.dir, commit, prefix)
}

type AccountDeployer struct {
	Account Account
	Project string
	RepoDir string

	Ops hosting.Ops

	provider string
	url      string
}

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

func (d *AccountDeployer) URL() string { return d.url }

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

func (d *AccountDeployer) Preflight(a Artifact) error {
	provider, _, err := d.pick(a.Tree)
	if err != nil || provider != "cloudflare" {
		return err
	}
	_, missing, err := d.runtimeKeys()
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		return errors.New(projectenv.AddKeyAdvice(missing, "Production"))
	}
	return nil
}

func (d *AccountDeployer) runtimeKeys() (map[string]string, []projectenv.Declared, error) {
	if d.Account.Keys == nil {
		return nil, nil, nil
	}
	return d.Account.Keys.Runtime(d.Project, projectenv.Production)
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
		secrets, _, err := d.runtimeKeys()
		if err != nil {
			return "", err
		}
		r, err := d.ops().DeployCloudflare(ctx, hosting.CloudflareAccount{Token: d.Account.Cloudflare.Token, Account: d.Account.Cloudflare.ID},
			hosting.CloudflareDeploy{Name: name, Dist: a.Dir, Project: info, Secrets: secrets})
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

func ProductionLine(a Account) string {
	return ProductionLineFor(a.Cloudflare.Token != "", a.Vercel.Token != "")
}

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
