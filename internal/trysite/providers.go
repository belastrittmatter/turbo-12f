package trysite

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/hosting"
)

// Provider is a hosting account the factory publishes test sites on.
type Provider interface {
	// Name is "cloudflare" or "vercel", as the rows record it.
	Name() string
	// ServesServer says whether the provider can run a project's Worker; Vercel serves static files only.
	ServesServer() bool
	Publish(ctx context.Context, s Site) (Published, error)
	// Delete removes what Publish created: the site's resource and the databases (by name) that came with it.
	Delete(ctx context.Context, resource string, databases []string) error
}

// Site is one project's test site to publish.
type Site struct {
	// Name is the site's name at the provider (try-<project>).
	Name string
	// Dist is the project's built output.
	Dist    string
	Project hosting.Project
	// Domain is the address under the factory's test domain, "" to use the provider's own.
	Domain string
	// Databases maps a D1 binding of the project to the name its test copy gets.
	Databases map[string]string
}

// Published is a site that is up.
type Published struct {
	URL  string
	Note string
}

type vercelProvider struct {
	ops  hosting.Ops
	acct hosting.VercelAccount
}

func (vercelProvider) Name() string       { return "vercel" }
func (vercelProvider) ServesServer() bool { return false }

func (p vercelProvider) Publish(ctx context.Context, s Site) (Published, error) {
	dir := s.Dist
	if rel, ok := hosting.StaticDir(s.Project.Config, func(rel string) bool { return fileExists(dir, rel) }); ok {
		dir = joinDir(dir, rel)
	}
	r, err := p.ops.DeployVercel(ctx, p.acct, hosting.VercelDeploy{Project: s.Name, Dir: dir, Production: true, Public: true, Domain: s.Domain})
	return Published{URL: r.URL, Note: r.Note}, err
}

func (p vercelProvider) Delete(ctx context.Context, resource string, _ []string) error {
	return p.ops.DeleteVercelProject(ctx, p.acct, resource)
}

type cloudflareProvider struct {
	ops  hosting.Ops
	acct hosting.CloudflareAccount
}

func (cloudflareProvider) Name() string       { return "cloudflare" }
func (cloudflareProvider) ServesServer() bool { return true }

func (p cloudflareProvider) Publish(ctx context.Context, s Site) (Published, error) {
	r, err := p.ops.DeployCloudflare(ctx, p.acct, hosting.CloudflareDeploy{Name: s.Name, Dist: s.Dist, Project: s.Project, D1Names: s.Databases, Domain: s.Domain})
	return Published{URL: r.URL, Note: r.Note}, err
}

func (p cloudflareProvider) Delete(ctx context.Context, resource string, databases []string) error {
	if err := p.ops.DeleteWorker(ctx, p.acct, resource); err != nil {
		return err
	}
	for _, name := range databases {
		if name == "" {
			continue
		}
		if err := p.ops.DeleteD1ByName(ctx, p.acct, name); err != nil {
			return err
		}
	}
	return nil
}

// Providers lists the accounts the config holds, Cloudflare first: it runs a project's Worker, Vercel does not. ops
// makes their calls (hosting.Adapter outside tests).
func (c Config) Providers(ops hosting.Ops) []Provider {
	var out []Provider
	if c.CloudflareToken != "" && c.CloudflareAccount != "" {
		out = append(out, cloudflareProvider{ops, hosting.CloudflareAccount{Token: c.CloudflareToken, Account: c.CloudflareAccount}})
	}
	if c.VercelToken != "" {
		out = append(out, vercelProvider{ops, hosting.VercelAccount{Token: c.VercelToken, Team: c.VercelTeam}})
	}
	return out
}

func joinDir(dir, rel string) string {
	if rel == "." || rel == "" {
		return dir
	}
	return strings.TrimRight(dir, "/") + "/" + rel
}

func fileExists(dir, rel string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel)))
	return err == nil
}
