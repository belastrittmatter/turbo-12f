package hosting

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	core "github.com/huyle-gradion/turbo-12f/internal/hosting"
)

const CloudflareBase = "https://api.cloudflare.com/client/v4"

type Cloudflare struct {
	Token    string
	Account  string
	BaseURL  string
	HTTP     *http.Client
	Wrangler []string
	Run      core.Exec
	Timeout  time.Duration
}

func (c Cloudflare) api() apiClient {
	base := c.BaseURL
	if base == "" {
		base = CloudflareBase
	}
	return apiClient{provider: "Cloudflare", base: base, token: c.Token, http: c.HTTP}
}

func (c Cloudflare) acct(p string) string { return "/accounts/" + url.PathEscape(c.Account) + p }

type cfEnvelope[T any] struct {
	Result T `json:"result"`
}

func (c Cloudflare) wrangler(ctx context.Context, dir string, args ...string) (string, error) {
	argv := slices.Concat(c.Wrangler, args)
	if len(c.Wrangler) == 0 {
		argv = slices.Concat(core.DefaultWrangler, args)
	}
	run := c.Run
	if run == nil {
		run = core.OSExec
	}
	env := []string{"CLOUDFLARE_API_TOKEN=" + c.Token, "CLOUDFLARE_ACCOUNT_ID=" + c.Account, "WRANGLER_SEND_METRICS=false", "CI=true", "NO_COLOR=1"}
	if c.BaseURL != "" {
		env = append(env, "CLOUDFLARE_API_BASE_URL="+c.BaseURL)
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return run(ctx, dir, env, argv...)
}

func (c Cloudflare) D1ID(ctx context.Context, name string) (string, error) {
	var found cfEnvelope[[]struct {
		UUID string `json:"uuid"`
		Name string `json:"name"`
	}]
	if err := c.api().do(ctx, http.MethodGet, c.acct("/d1/database?name="+url.QueryEscape(name)), nil, nil, nil, &found); err != nil {
		return "", err
	}
	for _, d := range found.Result {
		if d.Name == name {
			return d.UUID, nil
		}
	}
	var created cfEnvelope[struct {
		UUID string `json:"uuid"`
	}]
	if err := c.api().do(ctx, http.MethodPost, c.acct("/d1/database"), nil, map[string]string{"name": name}, nil, &created); err != nil {
		return "", err
	}
	if created.Result.UUID == "" {
		return "", fmt.Errorf("Cloudflare: creating the D1 database %q answered no id", name)
	}
	return created.Result.UUID, nil
}

var workersDevURL = regexp.MustCompile(`https://[A-Za-z0-9][A-Za-z0-9.-]*\.workers\.dev`)

func (c Cloudflare) Deploy(ctx context.Context, d core.CloudflareDeploy) (core.CloudflareResult, error) {
	res := core.CloudflareResult{Worker: d.Name}
	work, err := os.MkdirTemp("", "t12-deploy-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(work)
	if err := copyTree(d.Dist, filepath.Join(work, "dist")); err != nil {
		return res, err
	}
	for rel, data := range d.Project.Migrations {
		target := filepath.Join(work, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return res, err
		}
		if err := os.WriteFile(target, data, 0o644); err != nil {
			return res, err
		}
	}

	cfg := d.Project.Config
	render := core.Render{Name: d.Name, Domain: d.Domain, D1IDs: map[string]string{}, D1Name: map[string]string{}}
	exists := func(rel string) bool {
		_, err := os.Stat(filepath.Join(work, "dist", filepath.FromSlash(rel)))
		return err == nil
	}
	if cfg == nil {
		blank, err := core.ParseWorkerConfig([]byte(`{"compatibility_date":"` + time.Now().UTC().Format("2006-01-02") + `"}`))
		if err != nil {
			return res, err
		}
		cfg = &blank
	}
	if cfg.Main() != "" {
		switch {
		case exists("worker/index.js"):
			render.Main = "dist/worker/index.js"
		case exists("worker/index.mjs"):
			render.Main = "dist/worker/index.mjs"
		default:
			return res, fmt.Errorf("the build left no Worker bundle (dist/worker/index.js) to deploy")
		}
	}
	if rel, ok := core.StaticDir(cfg, exists); ok {
		render.AssetsDir = "./" + path.Join("dist", rel)
	} else if cfg.Main() == "" {
		return res, fmt.Errorf("the build left no index.html to serve")
	}
	for _, b := range cfg.D1() {
		name := cmpOr(d.D1Names[b.Binding], b.Name)
		id, err := c.D1ID(ctx, name)
		if err != nil {
			return res, err
		}
		render.D1IDs[b.Binding] = id
		render.D1Name[b.Binding] = name
		res.D1 = append(res.D1, id)
	}
	rendered, err := cfg.Render(render)
	if err != nil {
		return res, err
	}
	if err := os.WriteFile(filepath.Join(work, "wrangler.json"), rendered, 0o644); err != nil {
		return res, err
	}
	for _, b := range cfg.D1() {
		if len(d.Project.Migrations) == 0 {
			break
		}
		if out, err := c.wrangler(ctx, work, "d1", "migrations", "apply", cmpOr(d.D1Names[b.Binding], b.Name), "--remote", "--config", "wrangler.json"); err != nil {
			return res, fmt.Errorf("applying the D1 migrations failed: %w\n%s", err, lastLines(out, 8))
		}
	}
	out, err := c.wrangler(ctx, work, "deploy", "--config", "wrangler.json")
	if err != nil {
		return res, fmt.Errorf("wrangler deploy failed: %w\n%s", err, lastLines(out, 12))
	}
	for _, name := range slices.Sorted(maps.Keys(d.Secrets)) {
		body := map[string]string{"name": name, "text": d.Secrets[name], "type": "secret_text"}
		if err := c.api().do(ctx, http.MethodPut, c.acct("/workers/scripts/"+url.PathEscape(d.Name)+"/secrets"), nil, body, nil, nil); err != nil {
			return res, fmt.Errorf("setting the secret %s on %s failed: %w", name, d.Name, err)
		}
	}
	switch {
	case d.Domain != "":
		res.URL = "https://" + d.Domain
	default:
		if m := workersDevURL.FindString(out); m != "" {
			res.URL = m
		} else if sub, err := c.subdomain(ctx); err == nil && sub != "" {
			res.URL = "https://" + d.Name + "." + sub + ".workers.dev"
		} else {
			return res, fmt.Errorf("wrangler deployed %s but printed no address, and the account's workers.dev subdomain is unknown", d.Name)
		}
	}
	if d.Domain != "" {
		if m := workersDevURL.FindString(out); m != "" {
			res.Note = "also at " + m
		}
	}
	return res, nil
}

func (c Cloudflare) subdomain(ctx context.Context) (string, error) {
	var r cfEnvelope[struct {
		Subdomain string `json:"subdomain"`
	}]
	err := c.api().do(ctx, http.MethodGet, c.acct("/workers/subdomain"), nil, nil, nil, &r)
	return r.Result.Subdomain, err
}

func (c Cloudflare) DeleteWorker(ctx context.Context, name string) error {
	err := c.api().do(ctx, http.MethodDelete, c.acct("/workers/scripts/"+url.PathEscape(name)+"?force=true"), nil, nil, nil, nil)
	if err != nil && !core.IsNotFound(err) {
		return err
	}
	return nil
}

func (c Cloudflare) DeleteD1(ctx context.Context, id string) error {
	err := c.api().do(ctx, http.MethodDelete, c.acct("/d1/database/"+url.PathEscape(id)), nil, nil, nil, nil)
	if err != nil && !core.IsNotFound(err) {
		return err
	}
	return nil
}

func (c Cloudflare) DeleteD1ByName(ctx context.Context, name string) error {
	var found cfEnvelope[[]struct {
		UUID string `json:"uuid"`
		Name string `json:"name"`
	}]
	if err := c.api().do(ctx, http.MethodGet, c.acct("/d1/database?name="+url.QueryEscape(name)), nil, nil, nil, &found); err != nil {
		return err
	}
	for _, d := range found.Result {
		if d.Name == name {
			if err := c.DeleteD1(ctx, d.UUID); err != nil {
				return err
			}
		}
	}
	return nil
}

// Verify asks Cloudflare for the account, which needs the token's "Account read" permission, costs nothing and
// changes nothing.
func (c Cloudflare) Verify(ctx context.Context) error {
	return c.api().do(ctx, http.MethodGet, c.acct(""), nil, nil, nil, nil)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}
