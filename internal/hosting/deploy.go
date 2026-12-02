package hosting

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// The variables a release's production step reads its deploy account from (wrangler's own names for Cloudflare, the
// Vercel CLI's for Vercel).
const (
	CloudflareTokenEnv   = "CLOUDFLARE_API_TOKEN"
	CloudflareAccountEnv = "CLOUDFLARE_ACCOUNT_ID"
	VercelTokenEnv       = "VERCEL_TOKEN"
	VercelTeamEnv        = "VERCEL_TEAM"
)

// Ops are the provider calls a deploy makes. They reach the network, so the core makes them through Adapter
// (`t12-adapter hosting`); internal/adapters/hosting holds the HTTP code.
type Ops interface {
	DeployCloudflare(ctx context.Context, a CloudflareAccount, d CloudflareDeploy) (CloudflareResult, error)
	DeployVercel(ctx context.Context, a VercelAccount, d VercelDeploy) (VercelResult, error)
	// DeleteWorker, DeleteD1ByName and DeleteVercelProject treat what is already gone as done.
	DeleteWorker(ctx context.Context, a CloudflareAccount, name string) error
	DeleteD1ByName(ctx context.Context, a CloudflareAccount, name string) error
	DeleteVercelProject(ctx context.Context, a VercelAccount, name string) error
	// CheckHealth asks a freshly deployed site's front page until it answers.
	CheckHealth(ctx context.Context, siteURL string) error
}

// CloudflareAccount is a Cloudflare API token and the account it deploys to.
type CloudflareAccount struct {
	Token   string `json:"token"`
	Account string `json:"account"`
}

// VercelAccount is a Vercel token and, for a team, its slug or id (team_...).
type VercelAccount struct {
	Token string `json:"token"`
	Team  string `json:"team,omitempty"`
}

// CloudflareDeploy is one deployment of a built project.
type CloudflareDeploy struct {
	// Name is the Worker's name.
	Name string
	// Dist is the built output of the project (its dist/ folder): the static files and the prebuilt Worker.
	Dist    string
	Project Project
	// D1Names renames a D1 database by binding (a test site gets its own, named after the site).
	D1Names map[string]string
	// Domain is a custom domain to serve the Worker on.
	Domain string
}

// CloudflareResult is a finished deployment.
type CloudflareResult struct {
	URL    string
	Worker string
	// D1 lists the databases the deploy created or found, by id, so they can be deleted again.
	D1   []string
	Note string
}

// VercelDeploy is one deployment of a folder of static files.
type VercelDeploy struct {
	// Project is the Vercel project's name; it is created by the first deployment.
	Project string
	// Dir holds the static files.
	Dir string
	// Production publishes under the project's production domain instead of a preview URL.
	Production bool
	// Public turns off Vercel Authentication on the project, so anyone can open the site (a test site is for
	// sharing; a production site is the owner's setting and is left as they have it).
	Public bool
	// Domain, when set, is attached to the project once the deployment is ready (a failure to attach it is
	// reported in Result.Note and the Vercel URL is used).
	Domain string
}

// VercelResult is a finished deployment.
type VercelResult struct {
	ID      string
	Project string
	// URL is where the site is: the custom domain when it attached, else Vercel's production alias, else the
	// deployment's own URL.
	URL  string
	Note string
}

// APIError is a provider answering with a failure. Its text carries the HTTP status, so a deploy that fails on a
// rejected token is classified as a credential problem (devops.Classify) and not as an incident.
type APIError struct {
	Provider string
	Status   int
	Code     string
	Message  string
	// Missing lists what the provider says it lacks (Vercel: the digests of files not uploaded yet).
	Missing []string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: HTTP %d: %s", e.Provider, e.Status, strings.TrimSpace(e.Message))
}

// IsNotFound says whether err is a provider's 404.
func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == 404
}

var validVercelName = regexp.MustCompile(`[^a-z0-9._-]+`)

// ProjectName is a Vercel project name made from s: lowercase letters, digits, '.', '_' and '-', at most 100.
func ProjectName(s string) string {
	s = validVercelName.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-._")
	for strings.Contains(s, "---") {
		s = strings.ReplaceAll(s, "---", "--")
	}
	if len(s) > 100 {
		s = strings.Trim(s[:100], "-._")
	}
	return s
}

// DefaultWrangler is how wrangler is run when the caller names no other command: the networked worker step has node
// and fetches wrangler itself. T12_WRANGLER overrides it in the environment (see WranglerFromEnv).
var DefaultWrangler = []string{"npx", "--yes", "wrangler@4"}

// WranglerEnv names the variable that replaces DefaultWrangler with a command line (split on spaces).
const WranglerEnv = "T12_WRANGLER"

// WranglerFromEnv is the command that runs wrangler: T12_WRANGLER's words, else DefaultWrangler.
func WranglerFromEnv(getenv func(string) string) []string {
	if f := strings.Fields(getenv(WranglerEnv)); len(f) > 0 {
		return f
	}
	return DefaultWrangler
}

// Exec runs a command in dir with env (KEY=VALUE, added to the process environment) and returns its output.
type Exec func(ctx context.Context, dir string, env []string, argv ...string) (string, error)

// OSExec runs the command on this host. The output is scrubbed of every secret the process registered.
func OSExec(ctx context.Context, dir string, env []string, argv ...string) (string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	text := runner.Scrub(out.String())
	if err != nil {
		return text, fmt.Errorf("%s: %w", strings.Join(argv[:min(len(argv), 3)], " "), err)
	}
	return text, nil
}
