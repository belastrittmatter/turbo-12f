package hosting

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"strings"
)

// ConfigFiles are the wrangler configuration files a project may carry, in the order they are looked for. Only the
// JSON forms are read; a wrangler.toml project is not supported.
var ConfigFiles = []string{"wrangler.jsonc", "wrangler.json"}

// serverBindings are the wrangler keys that give a Worker something to run next to its static files. A project that
// declares any of them cannot be served from static files alone.
var serverBindings = []string{
	"d1_databases", "kv_namespaces", "r2_buckets", "durable_objects", "queues", "services", "ai", "vectorize",
	"hyperdrive", "analytics_engine_datasets", "browser", "send_email", "workflows", "mtls_certificates",
	"dispatch_namespaces", "containers", "pipelines",
}

// Project is what a deploy needs to know about a project at one commit: its wrangler configuration and whether it
// needs a server. A project with no wrangler configuration is a static site.
type Project struct {
	// Config is the wrangler configuration, nil for a static project.
	Config *WorkerConfig
	// NeedsServer says the project needs its Worker (an API, a database, a queue...) and cannot be served as
	// static files. Why says what showed it.
	NeedsServer bool
	Why         string
	// Migrations are the D1 migration files, by path relative to the project root.
	Migrations map[string][]byte
}

// Reader reads files of a project at one commit. A file that does not exist is (nil, nil).
type Reader interface {
	FileAt(commit, path string) ([]byte, error)
	Files(commit, prefix string) ([]string, error)
}

// Inspect reads the wrangler configuration, the Worker's entry file and the D1 migrations of a commit.
func Inspect(r Reader, commit string) (Project, error) {
	var p Project
	var raw []byte
	for _, name := range ConfigFiles {
		b, err := r.FileAt(commit, name)
		if err != nil {
			return p, err
		}
		if b != nil {
			raw = b
			break
		}
	}
	if raw == nil {
		return p, nil
	}
	cfg, err := ParseWorkerConfig(raw)
	if err != nil {
		return p, err
	}
	p.Config = &cfg
	var source []byte
	if main := cfg.Main(); main != "" {
		if source, err = r.FileAt(commit, path.Clean(main)); err != nil {
			return p, err
		}
	}
	p.NeedsServer, p.Why = cfg.NeedsServer(source)
	for _, d := range cfg.D1() {
		dir := path.Clean(d.MigrationsDir)
		files, err := r.Files(commit, dir)
		if err != nil {
			return p, err
		}
		for _, f := range files {
			if !strings.HasSuffix(f, ".sql") {
				continue
			}
			b, err := r.FileAt(commit, f)
			if err != nil {
				return p, err
			}
			if p.Migrations == nil {
				p.Migrations = map[string][]byte{}
			}
			p.Migrations[f] = b
		}
	}
	return p, nil
}

// WorkerConfig is a parsed wrangler.jsonc.
type WorkerConfig struct {
	m map[string]any
}

// ParseWorkerConfig reads a wrangler.jsonc.
func ParseWorkerConfig(jsonc []byte) (WorkerConfig, error) {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(StripJSONC(jsonc)))
	if err := dec.Decode(&m); err != nil {
		return WorkerConfig{}, fmt.Errorf("wrangler configuration is not valid JSON: %w", err)
	}
	if m == nil {
		return WorkerConfig{}, fmt.Errorf("wrangler configuration is empty")
	}
	return WorkerConfig{m: m}, nil
}

// MarshalJSON writes the configuration as it was read, so a Project crosses to `t12-adapter hosting` whole.
func (c WorkerConfig) MarshalJSON() ([]byte, error) { return json.Marshal(c.m) }

// UnmarshalJSON reads a configuration MarshalJSON wrote.
func (c *WorkerConfig) UnmarshalJSON(b []byte) error {
	parsed, err := ParseWorkerConfig(b)
	if err != nil {
		return err
	}
	*c = parsed
	return nil
}

func (c WorkerConfig) str(key string) string {
	s, _ := c.m[key].(string)
	return s
}

// Name is the Worker's name in the configuration.
func (c WorkerConfig) Name() string { return c.str("name") }

// Main is the Worker's entry file, "" for a project that only serves assets.
func (c WorkerConfig) Main() string { return c.str("main") }

// AssetsDir is the directory the Worker serves its static files from, "" when it declares none.
func (c WorkerConfig) AssetsDir() string {
	a, _ := c.m["assets"].(map[string]any)
	s, _ := a["directory"].(string)
	return s
}

// NeedsServer says whether the Worker does more than serve the static files, and what showed it: a binding, a cron
// trigger, a Worker that runs before the assets, or an /api route in the entry file (source, which may be nil).
func (c WorkerConfig) NeedsServer(source []byte) (bool, string) {
	for _, key := range serverBindings {
		switch v := c.m[key].(type) {
		case nil:
		case []any:
			if len(v) > 0 {
				return true, "it uses " + bindingName(key)
			}
		case map[string]any:
			if len(v) > 0 {
				return true, "it uses " + bindingName(key)
			}
		default:
			return true, "it uses " + bindingName(key)
		}
	}
	if t, ok := c.m["triggers"].(map[string]any); ok {
		if crons, _ := t["crons"].([]any); len(crons) > 0 {
			return true, "it runs on a schedule"
		}
	}
	if a, ok := c.m["assets"].(map[string]any); ok {
		switch v := a["run_worker_first"].(type) {
		case bool:
			if v {
				return true, "its Worker runs before the static files"
			}
		case []any:
			if len(v) > 0 {
				return true, "its Worker runs before the static files"
			}
		}
	}
	if bytes.Contains(source, []byte(`"/api`)) || bytes.Contains(source, []byte(`'/api`)) || bytes.Contains(source, []byte("`/api")) {
		return true, "its Worker serves an /api"
	}
	return false, ""
}

func bindingName(key string) string {
	switch key {
	case "d1_databases":
		return "a D1 database"
	case "kv_namespaces":
		return "a KV namespace"
	case "r2_buckets":
		return "an R2 bucket"
	case "durable_objects":
		return "Durable Objects"
	case "queues":
		return "a queue"
	}
	return "the " + strings.ReplaceAll(key, "_", " ") + " binding"
}

// D1Binding is one D1 database a Worker is bound to.
type D1Binding struct {
	Binding       string
	Name          string
	MigrationsDir string
}

// D1 lists the D1 databases of the configuration.
func (c WorkerConfig) D1() []D1Binding {
	list, _ := c.m["d1_databases"].([]any)
	var out []D1Binding
	for _, item := range list {
		m, _ := item.(map[string]any)
		b := D1Binding{Binding: strAt(m, "binding"), Name: strAt(m, "database_name"), MigrationsDir: strAt(m, "migrations_dir")}
		if b.MigrationsDir == "" {
			b.MigrationsDir = "migrations"
		}
		out = append(out, b)
	}
	return out
}

func strAt(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// Render is the configuration a deploy uses: the project's own with the Worker's name, its prebuilt entry file, the
// ids of the D1 databases the deploy account holds (by binding) and, when given, a custom domain route. Everything
// else (compatibility date and flags, assets, vars) is kept.
type Render struct {
	Name   string
	Main   string
	D1IDs  map[string]string
	D1Name map[string]string
	// AssetsDir is where the static files are, relative to the configuration ("" keeps the project's own).
	AssetsDir string
	Domain    string
}

// Render returns the deploy configuration as JSON.
func (c WorkerConfig) Render(r Render) ([]byte, error) {
	m := cloneMap(c.m)
	m["name"] = r.Name
	if r.Main != "" {
		m["main"] = r.Main
	}
	delete(m, "build")
	delete(m, "env")
	if r.AssetsDir != "" {
		assets, _ := m["assets"].(map[string]any)
		if assets == nil {
			assets = map[string]any{}
		}
		assets["directory"] = r.AssetsDir
		m["assets"] = assets
	}
	if list, ok := m["d1_databases"].([]any); ok {
		for _, item := range list {
			d, _ := item.(map[string]any)
			if d == nil {
				continue
			}
			binding := strAt(d, "binding")
			if id := r.D1IDs[binding]; id != "" {
				d["database_id"] = id
				delete(d, "preview_database_id")
			}
			if name := r.D1Name[binding]; name != "" {
				d["database_name"] = name
			}
		}
	}
	if r.Domain != "" {
		routes, _ := m["routes"].([]any)
		routes = append(routes, map[string]any{"pattern": r.Domain, "custom_domain": true})
		m["routes"] = routes
	}
	return json.MarshalIndent(m, "", "  ")
}

func cloneMap(m map[string]any) map[string]any {
	b, _ := json.Marshal(m)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// StaticDir is the folder of an artifact (the project's dist/) that holds the static site: the configuration's
// assets directory when it lies under dist/, else dist/client, else dist/ itself. exists says whether a file of the
// artifact is there.
func StaticDir(cfg *WorkerConfig, exists func(rel string) bool) (string, bool) {
	var candidates []string
	if cfg != nil {
		if dir := path.Clean(strings.TrimPrefix(cfg.AssetsDir(), "./")); dir != "." && dir != "" {
			if rel, ok := strings.CutPrefix(dir, "dist/"); ok {
				candidates = append(candidates, rel)
			}
		}
	}
	candidates = append(candidates, "client", ".")
	for _, c := range candidates {
		if exists(path.Join(c, "index.html")) {
			return c, true
		}
	}
	return "", false
}
