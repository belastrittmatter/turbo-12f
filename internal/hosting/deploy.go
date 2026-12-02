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

const (
	CloudflareTokenEnv   = "CLOUDFLARE_API_TOKEN"
	CloudflareAccountEnv = "CLOUDFLARE_ACCOUNT_ID"
	VercelTokenEnv       = "VERCEL_TOKEN"
	VercelTeamEnv        = "VERCEL_TEAM"
)

type Ops interface {
	DeployCloudflare(ctx context.Context, a CloudflareAccount, d CloudflareDeploy) (CloudflareResult, error)
	DeployVercel(ctx context.Context, a VercelAccount, d VercelDeploy) (VercelResult, error)
	DeleteWorker(ctx context.Context, a CloudflareAccount, name string) error
	DeleteD1ByName(ctx context.Context, a CloudflareAccount, name string) error
	DeleteVercelProject(ctx context.Context, a VercelAccount, name string) error
	CheckHealth(ctx context.Context, siteURL string) error
}

type CloudflareAccount struct {
	Token   string `json:"token"`
	Account string `json:"account"`
}

type VercelAccount struct {
	Token string `json:"token"`
	Team  string `json:"team,omitempty"`
}

type CloudflareDeploy struct {
	Name    string
	Dist    string
	Project Project
	D1Names map[string]string
	Domain  string
	// Secrets are set on the Worker as secret text after the deploy: the integration keys of the environment it serves.
	Secrets map[string]string
}

type CloudflareResult struct {
	URL    string
	Worker string
	D1     []string
	Note   string
}

type VercelDeploy struct {
	Project    string
	Dir        string
	Production bool
	Public     bool
	Domain     string
}

type VercelResult struct {
	ID      string
	Project string
	URL     string
	Note    string
}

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

func IsNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == 404
}

var validVercelName = regexp.MustCompile(`[^a-z0-9._-]+`)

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

var DefaultWrangler = []string{"npx", "--yes", "wrangler@4"}

const WranglerEnv = "T12_WRANGLER"

func WranglerFromEnv(getenv func(string) string) []string {
	if f := strings.Fields(getenv(WranglerEnv)); len(f) > 0 {
		return f
	}
	return DefaultWrangler
}

type Exec func(ctx context.Context, dir string, env []string, argv ...string) (string, error)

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
