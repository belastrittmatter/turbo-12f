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
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/envname"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

const KeyEnv = "T12_PROJECT_ENV_KEY"

var ErrNoKey = errors.New(KeyEnv + " is not set: the project variables key lives in the environment (a Vercel secret, or ~/.config/t12/env), never in the database")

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
	minRedact     = 6
)

type Entry struct {
	Name         string   `json:"name"`
	Environments []string `json:"environments"`
	UpdatedAt    string   `json:"updatedAt"`
	UpdatedBy    string   `json:"updatedBy,omitempty"`
}

type sealed struct {
	Name         string
	Environments []string
	Nonce        string
	Cipher       string
	UpdatedAt    time.Time
	UpdatedBy    string
}

type Store struct {
	Home record.Home
	key  string
}

func Open(h record.Home) Store { return Store{Home: h} }

func (s Store) WithKey(key string) Store { s.key = key; return s }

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

func (s Store) Set(project, name, value string, envs []string, by string) (Entry, error) {
	if err := checkProject(project); err != nil {
		return Entry{}, err
	}
	if err := envname.Valid(name); err != nil {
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

func (s Store) DeleteProject(project string) error {
	if err := checkProject(project); err != nil {
		return err
	}
	defer s.integrationCache().Drop(project)
	if _, err := s.Home.DB.ExecIdem(s.ctx(), `DELETE FROM project_integrations WHERE project = $1`, project); err != nil {
		return err
	}
	_, err := s.Home.DB.ExecIdem(s.ctx(), `DELETE FROM project_env_vars WHERE project = $1`, project)
	return err
}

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

// Inject hands the project's variables to the factory's own runs: building, testing and verifying. Integration keys
// (see integrations.go) are left out: those runs use fakes, so an agent in the cage never sees a real key.
func (s Store) Inject(env map[string]string, project, environment string) error {
	skip, err := s.integrationVars(project)
	if err != nil {
		return err
	}
	return s.inject(env, project, environment, skip)
}

// InjectWithKeys is Inject for a run that serves the project to a person (the local preview): integration keys included.
func (s Store) InjectWithKeys(env map[string]string, project, environment string) error {
	return s.inject(env, project, environment, nil)
}

func (s Store) inject(env map[string]string, project, environment string, skip map[string]bool) error {
	vars, err := s.Resolve(project, environment)
	if err != nil {
		return err
	}
	for k, v := range vars {
		if skip[k] {
			continue
		}
		env[k] = v
		if len(v) >= minRedact {
			runner.RegisterSecret(v)
		}
	}
	return nil
}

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

func (s Store) InjectForRequest(env map[string]string, request, environment string) error {
	project := ProjectOf(s.Home, request)
	if project == "" || checkProject(project) != nil {
		return nil
	}
	return s.Inject(env, project, environment)
}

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
