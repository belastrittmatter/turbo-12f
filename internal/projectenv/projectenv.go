// Package projectenv is the per-project environment-variable store: values are sealed with
// AES-256-GCM under a key file in the state home, never returned in plaintext after they are
// saved, and handed only to the processes a run, a preview or a deploy starts.
package projectenv

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// Environments a variable can be scoped to. Development is the factory's own runs (build, check,
// verify); Preview is the served preview of the project; Production is the deploy step.
const (
	Development = "development"
	Preview     = "preview"
	Production  = "production"
)

var Environments = []string{Development, Preview, Production}

const (
	MaxVars       = 100
	MaxValueBytes = 32 << 10
	keyBytes      = 32
	// minRedact is the shortest value the runner scrubs from command output; a one or two
	// character value ("1", "on") would mangle every line that contains it.
	minRedact = 6
)

var (
	namePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	// reservedPrefixes are the variables the sandbox sets for itself; a project must not move them.
	reservedPrefixes = []string{"XDG_", "GIT_", "T12_", "LD_", "DYLD_", "NODE_OPTIONS"}
	reservedNames    = []string{"HOME", "TMPDIR", "PATH", "GOCACHE", "GOENV", "GOFLAGS", "SHELL", "USER", "PWD"}
)

// Entry is what the store tells about a variable after it is saved: never the value.
type Entry struct {
	Name         string   `json:"name"`
	Environments []string `json:"environments"`
	UpdatedAt    string   `json:"updatedAt"`
	UpdatedBy    string   `json:"updatedBy,omitempty"`
}

type sealed struct {
	Name         string   `json:"name"`
	Environments []string `json:"environments"`
	Nonce        string   `json:"nonce"`
	Cipher       string   `json:"cipher"`
	UpdatedAt    string   `json:"updated_at"`
	UpdatedBy    string   `json:"updated_by,omitempty"`
}

type file struct {
	Project string   `json:"project"`
	Vars    []sealed `json:"vars"`
}

type Store struct {
	Home record.Home
}

func Open(h record.Home) Store { return Store{Home: h} }

func (s Store) dir() string          { return filepath.Join(s.Home.Dir, "project-env") }
func (s Store) keyPath() string      { return filepath.Join(s.dir(), "key") }
func (s Store) lockName() string     { return "project-env" }
func (s Store) path(p string) string { return filepath.Join(s.dir(), p+".json") }

func checkProject(p string) error {
	if p == "" || p == "." || p == ".." || strings.ContainsAny(p, `/\`) || strings.HasPrefix(p, ".") {
		return fmt.Errorf("%q is not a project name", p)
	}
	return nil
}

// ValidName says whether a variable name may be stored.
func ValidName(name string) error {
	if !namePattern.MatchString(name) {
		return errors.New("a variable name starts with a letter or underscore and holds letters, digits and underscores (at most 128)")
	}
	upper := strings.ToUpper(name)
	if slices.Contains(reservedNames, upper) {
		return fmt.Errorf("%s is set by the factory's sandbox and cannot be changed here", name)
	}
	for _, p := range reservedPrefixes {
		if strings.HasPrefix(upper, p) {
			return fmt.Errorf("%s is reserved for the factory's own sandbox", name)
		}
	}
	return nil
}

func normalizeEnvs(envs []string) ([]string, error) {
	if len(envs) == 0 {
		return slices.Clone(Environments), nil
	}
	out := make([]string, 0, len(envs))
	for _, e := range envs {
		e = strings.ToLower(strings.TrimSpace(e))
		if !slices.Contains(Environments, e) {
			return nil, fmt.Errorf("%q is not an environment: use development, preview or production", e)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return slices.Index(Environments, a) - slices.Index(Environments, b) })
	return out, nil
}

// aead loads the key, creating it (0600, never overwritten) when create is set.
func (s Store) aead(create bool) (cipher.AEAD, error) {
	key, err := os.ReadFile(s.keyPath())
	if errors.Is(err, fs.ErrNotExist) {
		if !create {
			return nil, err
		}
		if err := store.MkdirPrivate(s.dir()); err != nil {
			return nil, err
		}
		fresh := make([]byte, keyBytes)
		if _, err := rand.Read(fresh); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(s.keyPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			return s.aead(false)
		}
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(fresh); err != nil {
			f.Close()
			os.Remove(s.keyPath())
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		key = fresh
	} else if err != nil {
		return nil, err
	}
	if len(key) != keyBytes {
		return nil, fmt.Errorf("%s is not a %d-byte key", s.keyPath(), keyBytes)
	}
	if info, err := os.Stat(s.keyPath()); err == nil && info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s holds the project secrets key but others can read it (mode %v): chmod 600 it", s.keyPath(), info.Mode().Perm())
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func aad(project, name string) []byte { return []byte(project + "\x00" + name) }

func (s Store) read(project string) (file, error) {
	var f file
	err := store.LoadJSON(s.path(project), &f)
	if errors.Is(err, fs.ErrNotExist) {
		return file{Project: project}, nil
	}
	return f, err
}

func (s Store) write(f file) error {
	if err := store.MkdirPrivate(s.dir()); err != nil {
		return err
	}
	return store.SaveJSON(s.path(f.Project), f)
}

func entryOf(v sealed) Entry {
	return Entry{Name: v.Name, Environments: slices.Clone(v.Environments), UpdatedAt: v.UpdatedAt, UpdatedBy: v.UpdatedBy}
}

// List is every variable of a project by name, without values.
func (s Store) List(project string) ([]Entry, error) {
	if err := checkProject(project); err != nil {
		return nil, err
	}
	f, err := s.read(project)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(f.Vars))
	for _, v := range f.Vars {
		out = append(out, entryOf(v))
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// Set saves a variable (a new one, or a new value for the name), sealed. envs empty means all
// three environments.
func (s Store) Set(project, name, value string, envs []string, by string) (Entry, error) {
	if err := checkProject(project); err != nil {
		return Entry{}, err
	}
	if err := ValidName(name); err != nil {
		return Entry{}, err
	}
	if value == "" {
		return Entry{}, errors.New("a variable needs a value")
	}
	if len(value) > MaxValueBytes {
		return Entry{}, fmt.Errorf("a value is at most %d bytes", MaxValueBytes)
	}
	if strings.ContainsRune(value, 0) {
		return Entry{}, errors.New("a value cannot hold a NUL byte")
	}
	scopes, err := normalizeEnvs(envs)
	if err != nil {
		return Entry{}, err
	}
	var out Entry
	err = s.Home.Lock(s.lockName(), func() error {
		g, err := s.aead(true)
		if err != nil {
			return err
		}
		f, err := s.read(project)
		if err != nil {
			return err
		}
		nonce := make([]byte, g.NonceSize())
		if _, err := rand.Read(nonce); err != nil {
			return err
		}
		v := sealed{
			Name: name, Environments: scopes,
			Nonce:     base64.StdEncoding.EncodeToString(nonce),
			Cipher:    base64.StdEncoding.EncodeToString(g.Seal(nil, nonce, []byte(value), aad(project, name))),
			UpdatedAt: time.Now().UTC().Format(time.RFC3339), UpdatedBy: by,
		}
		if i := slices.IndexFunc(f.Vars, func(x sealed) bool { return x.Name == name }); i >= 0 {
			f.Vars[i] = v
		} else {
			if len(f.Vars) >= MaxVars {
				return fmt.Errorf("a project holds at most %d variables", MaxVars)
			}
			f.Vars = append(f.Vars, v)
		}
		f.Project = project
		out = entryOf(v)
		return s.write(f)
	})
	return out, err
}

// Delete removes one variable; it reports whether the name existed.
func (s Store) Delete(project, name string) (bool, error) {
	if err := checkProject(project); err != nil {
		return false, err
	}
	found := false
	err := s.Home.Lock(s.lockName(), func() error {
		f, err := s.read(project)
		if err != nil {
			return err
		}
		before := len(f.Vars)
		f.Vars = slices.DeleteFunc(f.Vars, func(v sealed) bool { return v.Name == name })
		if found = len(f.Vars) != before; !found {
			return nil
		}
		f.Project = project
		return s.write(f)
	})
	return found, err
}

// DeleteProject drops every variable of a project (the project is being deleted).
func (s Store) DeleteProject(project string) error {
	if err := checkProject(project); err != nil {
		return err
	}
	return s.Home.Lock(s.lockName(), func() error {
		if err := os.Remove(s.path(project)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

// Resolve is the plaintext variables of one environment of a project, for a process the factory
// is about to start. Nothing else reads values back.
func (s Store) Resolve(project, environment string) (map[string]string, error) {
	if err := checkProject(project); err != nil {
		return nil, err
	}
	f, err := s.read(project)
	if err != nil || len(f.Vars) == 0 {
		return nil, err
	}
	out := map[string]string{}
	var g cipher.AEAD
	for _, v := range f.Vars {
		if !slices.Contains(v.Environments, environment) {
			continue
		}
		if g == nil {
			if g, err = s.aead(false); err != nil {
				return nil, err
			}
		}
		nonce, err := base64.StdEncoding.DecodeString(v.Nonce)
		if err != nil {
			return nil, fmt.Errorf("variable %s: %w", v.Name, err)
		}
		sealedValue, err := base64.StdEncoding.DecodeString(v.Cipher)
		if err != nil {
			return nil, fmt.Errorf("variable %s: %w", v.Name, err)
		}
		plain, err := g.Open(nil, nonce, sealedValue, aad(project, v.Name))
		if err != nil {
			return nil, fmt.Errorf("variable %s cannot be opened with this state home's key", v.Name)
		}
		out[v.Name] = string(plain)
	}
	return out, nil
}

// Inject adds a project's variables of one environment to a process environment and has the
// runner scrub their values from every command output it records. It is the one seam through which a
// stored value reaches a process. An unreadable store is an error: a run that silently lacks
// its variables would fail in a way nobody can trace.
func (s Store) Inject(env map[string]string, project, environment string) error {
	vars, err := s.Resolve(project, environment)
	if err != nil {
		return err
	}
	for k, v := range vars {
		env[k] = v
		if len(v) >= minRedact {
			runner.RegisterSecret(v)
		}
	}
	return nil
}

// ProjectOf is the project a conversation is bound to: the name its project-bound event records,
// else the folder name of the repository it binds.
func ProjectOf(h record.Home, request string) string {
	events, err := h.Events(request)
	if err != nil {
		return ""
	}
	name := ""
	for _, e := range events {
		switch e.Type {
		case record.EvRequestOpened:
			if p, _ := e.Detail["project"].(string); strings.TrimSpace(p) != "" && name == "" {
				name = strings.TrimSpace(p)
			}
		case record.EvProjectBound:
			if p, _ := e.Detail["project"].(string); strings.TrimSpace(p) != "" {
				name = strings.TrimSpace(p)
			} else if repo, _ := e.Detail["repo"].(string); strings.TrimSpace(repo) != "" {
				name = filepath.Base(repo)
			}
		}
	}
	return name
}

// InjectForRequest is Inject for the project a conversation belongs to; a conversation with no
// project has nothing to inject.
func (s Store) InjectForRequest(env map[string]string, request, environment string) error {
	project := ProjectOf(s.Home, request)
	if project == "" || checkProject(project) != nil {
		return nil
	}
	return s.Inject(env, project, environment)
}
