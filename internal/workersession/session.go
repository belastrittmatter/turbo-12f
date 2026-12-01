package workersession

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/credhome"
	"github.com/huyle-gradion/turbo-12f/internal/docs"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Config struct {
	Role           string
	Harness        string
	Model          string
	Thinking       string
	ScratchDir     string
	Files          fs.FS
	ReadOnlyPrompt bool
	WorkerPrompt   string
	AgyFinishNote  string
	AgySchema      any
	AgySettings    string
	Tools          []string
	HostTools      []map[string]any
	Env            map[string]string
	Environ        []string
	Cmd            []string
	OmpProfile     string
	Timeout        time.Duration
	BunBin         string
	RealHome       string
	Docs           bool
	DocsLog        string
}

type Prepared struct {
	Run    func(omprpc.Spec) omprpc.Outcome
	Finish func() []string
}

func Prepare(spec *omprpc.Spec, cfg Config) (Prepared, error) {
	if spec == nil {
		return Prepared{}, fmt.Errorf("%s: nil worker spec", cfg.Role)
	}
	switch cfg.Harness {
	case "agy", "omp", ccrpc.Harness:
	default:
		return Prepared{}, fmt.Errorf("%s: harness %q is not agy, omp or claude", cfg.Role, cfg.Harness)
	}

	files := cfg.Files
	if files == nil {
		files = factory.Files
	}
	env := maps.Clone(cfg.Env)
	if env == nil {
		env = map[string]string{}
	}
	environ := cfg.Environ
	if environ == nil {
		environ = os.Environ()
	}

	lookups := docs.Open(cfg.Docs, cfg.DocsLog)
	var agyHome string
	var once sync.Once
	var docLines []string
	finish := func() []string {
		once.Do(func() {
			docLines = lookups.Finish()
			if agyHome != "" {
				_ = os.RemoveAll(agyHome)
			}
		})
		return docLines
	}

	promptText, systemName, err := loadPrompt(files, cfg)
	if err != nil {
		finish()
		return Prepared{}, fmt.Errorf("%s: %w", cfg.Role, err)
	}

	var run func(omprpc.Spec) omprpc.Outcome
	switch cfg.Harness {
	case "agy":
		bun := cfg.BunBin
		if bun == "" {
			if bun, err = exec.LookPath("bun"); err != nil {
				finish()
				return Prepared{}, fmt.Errorf("%s: the agy guard hook needs `bun` on PATH: %w", cfg.Role, err)
			}
		}
		hookPath, err := writeEmbedded(cfg.ScratchDir, files, "agy/guard-hook.ts", "adapters/agy/guard-hook.ts")
		if err == nil {
			_, err = writeEmbedded(cfg.ScratchDir, files, "omp/guard.ts", "adapters/omp/guard.ts")
		}
		if err != nil {
			finish()
			return Prepared{}, fmt.Errorf("%s: %w", cfg.Role, err)
		}
		schemaPath := filepath.Join(cfg.ScratchDir, "schema.json")
		if err := writeSchema(schemaPath, cfg.AgySchema); err != nil {
			finish()
			return Prepared{}, err
		}
		realHome := cfg.RealHome
		if realHome == "" {
			realHome = credhome.Dir()
		}
		if agyHome, err = os.MkdirTemp("", "t12-agy-"); err != nil {
			finish()
			return Prepared{}, fmt.Errorf("%s: agy session: %w", cfg.Role, err)
		}
		baseSettings := cmp.Or(cfg.AgySettings, agyrpc.Settings(nil, nil))
		settings, err := agyrpc.WithDocs(lookups.Socket(), baseSettings, env)
		if err == nil {
			spec.Env, err = agyrpc.PrepareSession(agyrpc.HomeSpec{
				ScratchHome: agyHome, RealHome: realHome, WorkerPrompt: promptText,
				BunBin: bun, GuardHookPath: hookPath, DocsSocket: lookups.Socket(),
			}, environ, env)
		}
		if err != nil {
			finish()
			return Prepared{}, fmt.Errorf("%s: agy session: %w", cfg.Role, err)
		}
		spec.Argv = agyrpc.Argv(defaultCmd(cfg.Cmd, "agy"), agyrpc.Options{
			Model: cfg.Model, Thinking: cfg.Thinking, SchemaPath: schemaPath, Settings: settings,
			LogFile: filepath.Join(cfg.ScratchDir, "agy.log"),
		})
		spec.Label = agyrpc.AuthLabel(spec.Env, agyHome)
		spec.StartupTimeout = cmp.Or(spec.StartupTimeout, omprpc.DefaultStartupTimeout)
		run = agyrpc.RunWorker

	case "omp":
		var extensions []string
		if len(cfg.Tools) > 0 {
			guardTS, err := writeEmbedded(cfg.ScratchDir, files, "omp/guard.ts", "adapters/omp/guard.ts")
			if err != nil {
				finish()
				return Prepared{}, fmt.Errorf("%s: %w", cfg.Role, err)
			}
			extensions = []string{guardTS}
		}
		systemPath := filepath.Join(cfg.ScratchDir, systemName)
		overlayPath := filepath.Join(cfg.ScratchDir, "omp.yml")
		sessionDir := filepath.Join(cfg.ScratchDir, "omp-session")
		if err := os.MkdirAll(filepath.Dir(systemPath), 0o700); err != nil {
			finish()
			return Prepared{}, err
		}
		if err := os.WriteFile(systemPath, []byte(promptText), 0o600); err != nil {
			finish()
			return Prepared{}, err
		}
		if err := omprpc.WriteOverlay(overlayPath, nil); err != nil {
			finish()
			return Prepared{}, err
		}
		spec.Argv = omprpc.Argv(defaultCmd(cfg.Cmd, "omp"), omprpc.Options{
			Profile: cfg.OmpProfile, Model: cfg.Model, Thinking: cfg.Thinking,
			Tools: cfg.Tools, SystemPrompt: systemPath, Extensions: extensions,
			SessionDir: sessionDir, MaxTime: strconv.Itoa(int(cfg.Timeout.Seconds())), Overlay: overlayPath,
		})
		spec.Env = sandbox.WithEnv(environ, env)
		spec.HostTools = slices.Clone(cfg.HostTools)
		spec.StartupTimeout = cmp.Or(spec.StartupTimeout, omprpc.DefaultStartupTimeout)
		docs.Attach(spec, lookups.Socket())
		run = omprpc.RunWorker

	case ccrpc.Harness:
		maps.Copy(env, ccrpc.AuthEnv(environ))
		spec.Env = sandbox.WithEnv(environ, env)
		spec.HostTools = slices.Clone(cfg.HostTools)
		docs.Attach(spec, lookups.Socket())
		if err := ccrpc.Setup(spec, cfg.ScratchDir, cfg.Model, cfg.Thinking, promptText, cfg.Tools); err != nil {
			finish()
			return Prepared{}, fmt.Errorf("%s: %w", cfg.Role, err)
		}
		run = ccrpc.RunWorker
	}

	// The map is taken when the session starts, so a session resumed after the Engineer's work names its new files.
	inner := run
	run = func(s omprpc.Spec) omprpc.Outcome {
		s.Prompt += FileMap(s.Dir)
		return inner(s)
	}
	return Prepared{Run: run, Finish: finish}, nil
}

func loadPrompt(files fs.FS, cfg Config) (text string, basename string, err error) {
	if cfg.WorkerPrompt != "" {
		text = cfg.WorkerPrompt
		if cfg.Harness == "agy" && cfg.AgyFinishNote != "" {
			text += cfg.AgyFinishNote
		}
		return text, "system.md", nil
	}
	switch {
	case cfg.Harness == "agy" && cfg.ReadOnlyPrompt:
		raw, err := fs.ReadFile(files, "prompts/agy-readonly-worker.md")
		return string(raw) + cfg.AgyFinishNote, "agy-readonly-worker.md", err
	case cfg.Harness == "agy":
		raw, err := fs.ReadFile(files, "prompts/agy-worker.md")
		return string(raw), "agy-worker.md", err
	case cfg.ReadOnlyPrompt:
		raw, err := fs.ReadFile(files, "prompts/omp-readonly-worker.md")
		return string(raw), "omp-readonly-worker.md", err
	default:
		raw, err := fs.ReadFile(files, "prompts/omp-worker.md")
		return string(raw), "omp-worker.md", err
	}
}

func defaultCmd(cmd []string, binary string) []string {
	if len(cmd) > 0 {
		return cmd
	}
	return []string{binary}
}

func writeEmbedded(dir string, files fs.FS, rel, embedded string) (string, error) {
	data, err := fs.ReadFile(files, embedded)
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, data, 0o600)
}

func writeSchema(path string, v any) error {
	if v == nil {
		v = map[string]any{"type": "object"}
	}
	raw, err := store.Canonical(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o600)
}
