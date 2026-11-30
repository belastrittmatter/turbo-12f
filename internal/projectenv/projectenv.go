// Package projectenv is the per-project environment-variable store: values are sealed with
// AES-256-GCM, never returned in plaintext after they are saved, and handed only to the processes a run,
// a preview or a deploy starts. The ciphertexts are rows of project_env_vars in Postgres; the master key is
// never stored there: it comes from the environment variable T12_PROJECT_ENV_KEY (a Vercel secret on the
// cloud, ~/.config/t12/env on a host).
package projectenv

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// KeyEnv names the environment variable holding the master key: the base64 (or 64 hex digits) of 32 random bytes.
const KeyEnv = "T12_PROJECT_ENV_KEY"

// ErrNoKey is what a store reports when it needs the master key and the environment has none.
var ErrNoKey = errors.New(KeyEnv + " is not set: the project variables key lives in the environment (a Vercel secret, or ~/.config/t12/env), never in the database")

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

// sealed is one row of project_env_vars.
type sealed struct {
	Name         string
	Environments []string
	Nonce        string
	Cipher       string
	UpdatedAt    time.Time
	UpdatedBy    string
}

// Store reads and writes a project's variables through h's database. Its key is the environment's unless
// WithKey gave it one.
type Store struct {
	Home record.Home
	key  string
}

func Open(h record.Home) Store { return Store{Home: h} }

// WithKey is the store using key (in the format of KeyEnv) instead of the environment's.
func (s Store) WithKey(key string) Store { s.key = key; return s }

// GenerateKey is a new master key in the format KeyEnv takes.
func GenerateKey() string {
	fresh := make([]byte, keyBytes)
	if _, err := rand.Read(fresh); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(fresh)
}

func (s Store) ctx() context.Context { return context.Background() }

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

// ParseKey decodes a master key as KeyEnv gives it: base64 (standard, URL or unpadded) or 64 hex digits of 32 bytes.
func ParseKey(raw string) ([]byte, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrNoKey
	}
	if b, err := hex.DecodeString(raw); err == nil && len(b) == keyBytes {
		return b, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == keyBytes {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%s is not a %d-byte key (base64 or hex)", KeyEnv, keyBytes)
}

func (s Store) aead() (cipher.AEAD, error) {
	raw := s.key
	if raw == "" {
		raw = os.Getenv(KeyEnv)
	}
	key, err := ParseKey(raw)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func aad(project, name string) []byte { return []byte(project + "\x00" + name) }

const selectVars = `SELECT name, environments, nonce, cipher, updated_at, updated_by FROM project_env_vars`

func scanSealed(r db.Row) (sealed, error) {
	var v sealed
	return v, r.Scan(&v.Name, &v.Environments, &v.Nonce, &v.Cipher, &v.UpdatedAt, &v.UpdatedBy)
}

func (s Store) read(project string) ([]sealed, error) {
	res, err := s.Home.DB.Query(s.ctx(), selectVars+` WHERE project = $1 ORDER BY name`, project)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanSealed)
}

func entryOf(v sealed) Entry {
	return Entry{Name: v.Name, Environments: slices.Clone(v.Environments), UpdatedAt: v.UpdatedAt.UTC().Format(time.RFC3339), UpdatedBy: v.UpdatedBy}
}

// List is every variable of a project by name, without values.
func (s Store) List(project string) ([]Entry, error) {
	if err := checkProject(project); err != nil {
		return nil, err
	}
	vars, err := s.read(project)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(vars))
	for _, v := range vars {
		out = append(out, entryOf(v))
	}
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
	g, err := s.aead()
	if err != nil {
		return Entry{}, err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Entry{}, err
	}
	v := sealed{
		Name: name, Environments: scopes,
		Nonce:     base64.StdEncoding.EncodeToString(nonce),
		Cipher:    base64.StdEncoding.EncodeToString(g.Seal(nil, nonce, []byte(value), aad(project, name))),
		UpdatedAt: time.Now().UTC().Truncate(time.Second), UpdatedBy: by,
	}
	// The limit is checked in the statement itself, so two writers cannot both take the last slot.
	res, err := s.Home.DB.ExecIdem(s.ctx(), `
INSERT INTO project_env_vars (project, name, environments, nonce, cipher, updated_at, updated_by)
SELECT $1::text, $2::text, $3::jsonb, $4::text, $5::text, $6::timestamptz, $7::text
WHERE EXISTS (SELECT 1 FROM project_env_vars WHERE project = $1 AND name = $2)
   OR (SELECT count(*) FROM project_env_vars WHERE project = $1) < $8::bigint
ON CONFLICT (project, name) DO UPDATE SET environments = EXCLUDED.environments, nonce = EXCLUDED.nonce,
    cipher = EXCLUDED.cipher, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`,
		project, name, db.JSONValue{V: v.Environments}, v.Nonce, v.Cipher, v.UpdatedAt, by, int64(MaxVars))
	if err != nil {
		return Entry{}, err
	}
	if res.Affected == 0 {
		return Entry{}, fmt.Errorf("a project holds at most %d variables", MaxVars)
	}
	return entryOf(v), nil
}

// Delete removes one variable; it reports whether the name existed.
func (s Store) Delete(project, name string) (bool, error) {
	if err := checkProject(project); err != nil {
		return false, err
	}
	res, err := s.Home.DB.ExecIdem(s.ctx(), `DELETE FROM project_env_vars WHERE project = $1 AND name = $2`, project, name)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// DeleteProject drops every variable of a project (the project is being deleted).
func (s Store) DeleteProject(project string) error {
	if err := checkProject(project); err != nil {
		return err
	}
	_, err := s.Home.DB.ExecIdem(s.ctx(), `DELETE FROM project_env_vars WHERE project = $1`, project)
	return err
}

// Resolve is the plaintext variables of one environment of a project, for a process the factory
// is about to start. Nothing else reads values back.
func (s Store) Resolve(project, environment string) (map[string]string, error) {
	if err := checkProject(project); err != nil {
		return nil, err
	}
	res, err := s.Home.DB.Query(s.ctx(), selectVars+` WHERE project = $1 AND environments @> $2::jsonb ORDER BY name`,
		project, db.JSONValue{V: []string{environment}})
	if err != nil {
		return nil, err
	}
	vars, err := db.Collect(res, scanSealed)
	if err != nil || len(vars) == 0 {
		return nil, err
	}
	g, err := s.aead()
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, v := range vars {
		plain, err := open(g, project, v)
		if err != nil {
			return nil, err
		}
		out[v.Name] = plain
	}
	return out, nil
}

// open decrypts one stored variable.
func open(g cipher.AEAD, project string, v sealed) (string, error) {
	nonce, err := base64.StdEncoding.DecodeString(v.Nonce)
	if err != nil {
		return "", fmt.Errorf("variable %s: %w", v.Name, err)
	}
	sealedValue, err := base64.StdEncoding.DecodeString(v.Cipher)
	if err != nil {
		return "", fmt.Errorf("variable %s: %w", v.Name, err)
	}
	plain, err := g.Open(nil, nonce, sealedValue, aad(project, v.Name))
	if err != nil {
		return "", fmt.Errorf("variable %s cannot be opened with the key in %s", v.Name, KeyEnv)
	}
	return string(plain), nil
}

// Inject adds a project's variables of one environment to a process environment and has the
// runner scrub their values from every command output it records. It is the one seam through which a
// stored value reaches a process. An unreadable store, or a missing key, is an error: a run that silently lacks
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

// Seal encrypts plain with the master key for another store of secrets (the per-user connections). aad binds the
// ciphertext to its row, so a value copied to another row does not open. The master key is the one the project
// variables use; nothing is stored here.
func (s Store) Seal(aad, plain []byte) (nonce, cipherText string, err error) {
	g, err := s.aead()
	if err != nil {
		return "", "", err
	}
	n := make([]byte, g.NonceSize())
	if _, err := rand.Read(n); err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(n), base64.StdEncoding.EncodeToString(g.Seal(nil, n, plain, aad)), nil
}

// OpenSealed decrypts a value Seal produced under the same aad.
func (s Store) OpenSealed(aad []byte, nonce, cipherText string) ([]byte, error) {
	g, err := s.aead()
	if err != nil {
		return nil, err
	}
	n, err := base64.StdEncoding.DecodeString(nonce)
	if err != nil {
		return nil, err
	}
	c, err := base64.StdEncoding.DecodeString(cipherText)
	if err != nil {
		return nil, err
	}
	plain, err := g.Open(nil, n, c, aad)
	if err != nil {
		return nil, fmt.Errorf("a sealed value cannot be opened with the key in %s", KeyEnv)
	}
	return plain, nil
}
