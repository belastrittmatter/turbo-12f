// Package connections is the per-user store of factory credentials: each person's own GitHub (the GitHub App's
// user-to-server token from sign-in, refreshed before it expires), agy and omp credentials (API keys or sign-in files). A credential is
// sealed with the master key the project variables use (T12_PROJECT_ENV_KEY, see internal/projectenv), bound to its
// owner and kind, never logged and never read back to a browser: the only readers are the processes a run starts.
//
// Runs consume the credentials of the person who asked for them. The local factory resolves them from the database
// when it starts a job; the cloud worker is handed only a Grant, a random per-run reference that names the person,
// and resolves it from the same database. The Operator can turn on factory-wide fallback credentials
// (SharedEnv=1): then a person without their own connection runs on the factory's environment instead of failing.
package connections

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// The kinds of connection. One row per person and kind. GitHub comes from signing in; agy holds a Gemini API key or
// a Google sign-in file; omp holds an Anthropic key, an OpenAI key and/or its own sign-in file.
const (
	GitHub = "github"
	Agy    = "agy"
	Omp    = "omp"
	// Cloudflare and Vercel are the person's own hosting accounts: the release's production step deploys to them.
	// Neither is read by a run that does not deploy (see DeployKinds).
	Cloudflare = "cloudflare"
	Vercel     = "vercel"
)

// Kinds lists them in the order the page shows them.
var Kinds = []string{GitHub, Agy, Omp, Cloudflare, Vercel}

// DeployKinds are the kinds that put a project on the internet. Only a release's production step opens them.
var DeployKinds = []string{Cloudflare, Vercel}

// SharedEnv names the environment variable the Operator sets to 1 to let runs fall back to the factory's own
// credentials (GITHUB_TOKEN, ANTHROPIC_API_KEY, the host's agy/omp sign-in) when a person has not connected theirs.
const SharedEnv = "T12_SHARED_CREDENTIALS"

// Field names inside a sealed credential.
const (
	FieldAccessToken   = "access_token"
	FieldRefreshToken  = "refresh_token"
	FieldExpiresAt     = "expires_at"
	FieldRefreshExpiry = "refresh_expires_at"
	// FieldOAuthToken and FieldScope are the bytes of agy's sign-in files, base64 encoded (a file need not be text).
	FieldOAuthToken = "oauth_token"
	FieldScope      = "credential_scope"
	FieldGeminiKey  = "gemini_api_key"
	// FieldGCPProject is the Google Cloud project whose Gemini Enterprise licence a Google sign-in runs
	// under (agy's settings.json gcp.project); FieldGCPLocation is its region (gcp.location, "global" unless set).
	// Neither is secret, but they are sealed with the rest of the connection. Without a project a Google sign-in uses
	// the person's personal entitlement. See gcp.go.
	FieldGCPProject  = "gcp_project"
	FieldGCPLocation = "gcp_location"
	// FieldAuthJSON is omp's sign-in file (JSON text).
	FieldAuthJSON     = "auth_json"
	FieldAnthropicKey = "anthropic_api_key"
	FieldOpenAIKey    = "openai_api_key"
	// A Cloudflare connection is an API token with Workers Scripts Edit, D1 Edit and Account read, and the id of
	// the account it belongs to. A Vercel connection is a token and, for a team, the team's slug or id.
	FieldCloudflareToken   = "cloudflare_api_token"
	FieldCloudflareAccount = "cloudflare_account_id"
	FieldVercelToken       = "vercel_token"
	FieldVercelTeam        = "vercel_team"
)

// Fields lists what a connection of a kind can hold, in the order the page names them. A field is also what a person
// removes on its own, so a key they no longer want goes without disconnecting the rest.
var Fields = map[string][]string{
	GitHub: {FieldAccessToken},
	Agy:    {FieldGeminiKey, FieldOAuthToken, FieldGCPProject},
	Omp:    {FieldAnthropicKey, FieldOpenAIKey, FieldAuthJSON},

	Cloudflare: {FieldCloudflareToken, FieldCloudflareAccount},
	Vercel:     {FieldVercelToken, FieldVercelTeam},
}

// FieldTitle is a field as the page names it.
func FieldTitle(field string) string {
	switch field {
	case FieldAccessToken:
		return "GitHub sign-in"
	case FieldGeminiKey:
		return "Gemini API key"
	case FieldOAuthToken:
		return "Google sign-in"
	case FieldGCPProject:
		return "Google Cloud project"
	case FieldAuthJSON:
		return "omp sign-in"
	case FieldAnthropicKey:
		return "Anthropic API key"
	case FieldOpenAIKey:
		return "OpenAI API key"
	case FieldCloudflareToken:
		return "Cloudflare API token"
	case FieldCloudflareAccount:
		return "Cloudflare account id"
	case FieldVercelToken:
		return "Vercel token"
	case FieldVercelTeam:
		return "Vercel team"
	}
	return field
}

var (
	cloudflareAccountID = regexp.MustCompile(`^[0-9a-fA-F]{32}$`)
	vercelTeam          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
)

// MaxValueBytes bounds one field of a credential.
const MaxValueBytes = 64 << 10

var (
	// ErrBadInput marks a credential the person gave that cannot be stored.
	ErrBadInput = errors.New("invalid connection")
	// ErrNotConnected means the person has no connection of that kind.
	ErrNotConnected = errors.New("not connected")
	// ErrReconnect means the stored GitHub sign-in can no longer be refreshed: the person signs in with GitHub again.
	ErrReconnect = errors.New("GitHub sign-in expired")
)

// NotConnectedError names the missing connection in words a person can act on.
type NotConnectedError struct{ Kind string }

func (e *NotConnectedError) Error() string {
	if slices.Contains(DeployKinds, e.Kind) {
		return "Connect your own " + Title(e.Kind) + " account under Your connections to deploy there."
	}
	return "Connect " + Title(e.Kind) + " under Your connections first: runs use your own credentials."
}

func (e *NotConnectedError) Unwrap() error { return ErrNotConnected }

// Title is the name of a kind as the page shows it.
func Title(kind string) string {
	switch kind {
	case GitHub:
		return "GitHub"
	case Agy:
		return "agy"
	case Omp:
		return "omp"
	case Cloudflare:
		return "Cloudflare"
	case Vercel:
		return "Vercel"
	}
	return kind
}

// SharedAllowed says whether the Operator turned factory-wide fallback credentials on.
func SharedAllowed() bool { return sharedValue(os.Getenv(SharedEnv)) }

// SharedFor says whether the factory's own credentials may stand in for this person's: the Operator turned them on
// (SharedAllowed) and the person is an Operator, who runs the factory. A regular user always connects their own.
func (s Store) SharedFor(email string) bool {
	if !SharedAllowed() {
		return false
	}
	res, err := s.Home.DB.Query(s.ctx(), `SELECT operator FROM users WHERE email = $1`, normalize(email))
	if err != nil || res.Len() == 0 {
		return false
	}
	var op bool
	return res.Row(0).Scan(&op) == nil && op
}

func sharedValue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Status is what the store tells about a connection: never the credential.
type Status struct {
	Kind      string `json:"kind"`
	Connected bool   `json:"connected"`
	// Label is the readable part of the connection: the GitHub login. Empty for the others.
	Label     string `json:"label,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	// ExpiresAt is when the credential stops working without a refresh (GitHub only); empty when it does not expire.
	ExpiresAt string `json:"expiresAt,omitempty"`
	// Provides names what the connection holds (Fields), never a value.
	Provides []string `json:"provides,omitempty"`
	// LastUsedAt is when a run last opened the connection; empty when none did.
	LastUsedAt string `json:"lastUsedAt,omitempty"`
	// Reconnect is set when the GitHub sign-in can no longer be refreshed: the person signs in with GitHub again.
	Reconnect bool `json:"reconnect,omitempty"`
	// Licence says whose entitlement an agy connection runs on ("Personal Google account", "Google Cloud project
	// my-proj (global)", "Gemini API key"); empty for the other kinds.
	Licence string `json:"licence,omitempty"`
}

// Store reads and writes the connections through h's database. Its key is the environment's unless WithKey gave it
// one.
type Store struct {
	Home record.Home
	seal projectenv.Store
	now  func() time.Time
}

func Open(h record.Home) Store { return Store{Home: h, seal: projectenv.Open(h), now: time.Now} }

// WithKey is the store using key (in the format of projectenv.KeyEnv) instead of the environment's.
func (s Store) WithKey(key string) Store { s.seal = s.seal.WithKey(key); return s }

// WithClock is the store reading the time from now.
func (s Store) WithClock(now func() time.Time) Store { s.now = now; return s }

func (s Store) ctx() context.Context { return context.Background() }

func aad(email, kind string) []byte { return []byte("user-connection\x00" + email + "\x00" + kind) }

func normalize(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func validKind(kind string) bool {
	for _, k := range Kinds {
		if k == kind {
			return true
		}
	}
	return false
}

// credential is what a sealed row holds.
type credential map[string]string

func (c credential) validate(kind string) error {
	for k, v := range c {
		if len(v) > MaxValueBytes {
			return fmt.Errorf("%w: a value is at most %d bytes", ErrBadInput, MaxValueBytes)
		}
		if strings.ContainsRune(v, 0) {
			return fmt.Errorf("%w: a value cannot hold a NUL byte", ErrBadInput)
		}
		if strings.TrimSpace(v) == "" {
			delete(c, k)
		}
	}
	allowed := Fields[kind]
	held := 0
	for k := range c {
		if slices.Contains(allowed, k) || slices.Contains([]string{FieldRefreshToken, FieldExpiresAt, FieldRefreshExpiry, FieldScope}, k) || (kind == Agy && k == FieldGCPLocation) {
			if slices.Contains(allowed, k) {
				held++
			}
			continue
		}
		return fmt.Errorf("%w: %s does not hold %q", ErrBadInput, Title(kind), k)
	}
	if held == 0 {
		return fmt.Errorf("%w: give your %s credential first", ErrBadInput, Title(kind))
	}
	switch kind {
	case Cloudflare:
		if c[FieldCloudflareToken] == "" || c[FieldCloudflareAccount] == "" {
			return fmt.Errorf("%w: a Cloudflare connection needs both the API token and the account id", ErrBadInput)
		}
		if !cloudflareAccountID.MatchString(c[FieldCloudflareAccount]) {
			return fmt.Errorf("%w: a Cloudflare account id is 32 letters and digits (copy it from the dashboard's account home)", ErrBadInput)
		}
	case Vercel:
		if c[FieldVercelToken] == "" {
			return fmt.Errorf("%w: give your Vercel token (the team is optional)", ErrBadInput)
		}
		if t := c[FieldVercelTeam]; t != "" && !vercelTeam.MatchString(t) {
			return fmt.Errorf("%w: a Vercel team is its slug (cone-labs) or its id (team_...), not its display name", ErrBadInput)
		}
	}
	if kind == Agy && c[FieldGeminiKey] != "" && c[FieldOAuthToken] != "" {
		return fmt.Errorf("%w: agy takes a Gemini API key or a Google sign-in, not both", ErrBadInput)
	}
	if c[FieldScope] != "" && c[FieldOAuthToken] == "" {
		return fmt.Errorf("%w: a credential scope belongs with a Google sign-in", ErrBadInput)
	}
	if kind == Agy {
		if err := validateGCP(c); err != nil {
			return err
		}
	}
	return nil
}

type row struct {
	nonce, cipher, label string
	expires              float64
	updated              time.Time
}

func (s Store) read(email, kind string) (row, bool, error) {
	res, err := s.Home.DB.Query(s.ctx(), `SELECT nonce, cipher, label, coalesce(extract(epoch FROM expires_at), 0)::float8, updated_at
FROM user_connections WHERE email = $1 AND kind = $2`, email, kind)
	if err != nil || res.Len() == 0 {
		return row{}, false, err
	}
	var r row
	err = res.Row(0).Scan(&r.nonce, &r.cipher, &r.label, &r.expires, &r.updated)
	return r, err == nil, err
}

func (s Store) open(email, kind string, r row) (credential, error) {
	plain, err := s.seal.OpenSealed(aad(email, kind), r.nonce, r.cipher)
	if err != nil {
		return nil, fmt.Errorf("%s connection: %w", kind, err)
	}
	var c credential
	if err := json.Unmarshal(plain, &c); err != nil {
		return nil, fmt.Errorf("%s connection is unreadable", kind)
	}
	return c, nil
}

// Save seals a credential for the person and replaces the previous one of the kind. label is the readable part
// (the GitHub login) and expires the moment the credential stops working, zero if never.
func (s Store) Save(email, kind string, fields map[string]string, label string, expires time.Time) error {
	email = normalize(email)
	if email == "" || !validKind(kind) {
		return fmt.Errorf("%w: unknown connection %q", ErrBadInput, kind)
	}
	c := credential{}
	for k, v := range fields {
		c[k] = v
	}
	if err := c.validate(kind); err != nil {
		return err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	nonce, ct, err := s.seal.Seal(aad(email, kind), raw)
	if err != nil {
		return err
	}
	return s.write(email, kind, nonce, ct, label, expires)
}

// write stores a sealed row, replacing the person's previous one of the kind.
func (s Store) write(email, kind, nonce, ct, label string, expires time.Time) error {
	_, err := s.Home.DB.ExecIdem(s.ctx(), `
INSERT INTO user_connections (email, kind, nonce, cipher, label, expires_at, updated_at)
VALUES ($1::text, $2::text, $3::text, $4::text, $5::text, $6::timestamptz, $7::timestamptz)
ON CONFLICT (email, kind) DO UPDATE SET nonce = EXCLUDED.nonce, cipher = EXCLUDED.cipher, label = EXCLUDED.label,
    expires_at = EXCLUDED.expires_at, updated_at = EXCLUDED.updated_at`, email, kind, nonce, ct, label, nullTime(expires), s.now().UTC())
	return err
}

// Merge adds fields to what the person already has of a kind and keeps the rest: an omp connection can gain an OpenAI
// key without losing its Anthropic key. A field given empty is left as it is.
func (s Store) Merge(email, kind string, fields map[string]string) error {
	email = normalize(email)
	if email == "" || !validKind(kind) {
		return fmt.Errorf("%w: unknown connection %q", ErrBadInput, kind)
	}
	merged := credential{}
	var label string
	var expires time.Time
	if r, ok, err := s.read(email, kind); err != nil {
		return err
	} else if ok {
		if merged, err = s.open(email, kind, r); err != nil {
			return err
		}
		label = r.label
		if r.expires > 0 {
			expires = time.Unix(int64(r.expires), 0)
		}
	}
	for k, v := range fields {
		if strings.TrimSpace(v) != "" {
			merged[k] = v
		}
	}
	return s.Save(email, kind, merged, label, expires)
}

// RemoveField drops one thing a connection holds (an API key) and keeps the rest; a connection left holding nothing
// is deleted. It reports whether the person had it.
func (s Store) RemoveField(email, kind, field string) (bool, error) {
	email = normalize(email)
	if !slices.Contains(Fields[kind], field) {
		return false, fmt.Errorf("%w: %s does not hold %q", ErrBadInput, Title(kind), field)
	}
	r, ok, err := s.read(email, kind)
	if err != nil || !ok {
		return false, err
	}
	c, err := s.open(email, kind, r)
	if err != nil {
		return false, err
	}
	if c[field] == "" {
		return false, nil
	}
	delete(c, field)
	switch field {
	case FieldOAuthToken:
		delete(c, FieldScope)
		delete(c, FieldGCPProject)
		delete(c, FieldGCPLocation)
	case FieldGCPProject:
		delete(c, FieldGCPLocation)
	}
	var expires time.Time
	if r.expires > 0 {
		expires = time.Unix(int64(r.expires), 0)
	}
	if err := s.Save(email, kind, c, r.label, expires); err != nil {
		if errors.Is(err, ErrBadInput) {
			_, derr := s.Delete(email, kind)
			return derr == nil, derr
		}
		return false, err
	}
	return true, nil
}

// Touch records that a run opened the connections of these kinds, for the "last used" the owner sees. It is
// best effort: a run is never refused for want of a timestamp.
func (s Store) Touch(email string, kinds []string) {
	if len(kinds) == 0 {
		return
	}
	_, _ = s.Home.DB.Exec(s.ctx(), `UPDATE user_connections SET last_used_at = $3::timestamptz WHERE email = $1::text AND kind = ANY(string_to_array($2::text, ','))`,
		normalize(email), strings.Join(kinds, ","), s.now().UTC())
}

// Delete removes one connection; it reports whether the person had it.
func (s Store) Delete(email, kind string) (bool, error) {
	res, err := s.Home.DB.ExecIdem(s.ctx(), `DELETE FROM user_connections WHERE email = $1 AND kind = $2`, normalize(email), kind)
	if err != nil {
		return false, err
	}
	return res.Affected > 0, nil
}

// List is the status of every kind for the person, in Kinds order, without any credential.
func (s Store) List(email string) ([]Status, error) {
	email = normalize(email)
	res, err := s.Home.DB.Query(s.ctx(), `SELECT kind, label, coalesce(extract(epoch FROM expires_at), 0)::float8, updated_at, nonce, cipher,
coalesce(extract(epoch FROM last_used_at), 0)::float8 FROM user_connections WHERE email = $1`, email)
	if err != nil {
		return nil, err
	}
	have := map[string]Status{}
	for i := range res.Len() {
		var kind, label, nonce, ct string
		var exp, used float64
		var upd time.Time
		if err := res.Row(i).Scan(&kind, &label, &exp, &upd, &nonce, &ct, &used); err != nil {
			return nil, err
		}
		st := Status{Kind: kind, Connected: true, Label: label, UpdatedAt: upd.UTC().Format(time.RFC3339)}
		if exp > 0 {
			st.ExpiresAt = time.Unix(int64(exp), 0).UTC().Format(time.RFC3339)
		}
		if used > 0 {
			st.LastUsedAt = time.Unix(int64(used), 0).UTC().Format(time.RFC3339)
		}
		if c, err := s.open(email, kind, row{nonce: nonce, cipher: ct}); err == nil {
			for _, f := range Fields[kind] {
				if c[f] != "" {
					st.Provides = append(st.Provides, f)
				}
			}
			st.Licence = Licence(kind, c)
		}
		if kind == GitHub {
			st.Reconnect = s.githubNeedsReconnect(email, row{nonce: nonce, cipher: ct})
		}
		have[kind] = st
	}
	out := make([]Status, 0, len(Kinds))
	for _, k := range Kinds {
		st, ok := have[k]
		if !ok {
			st = Status{Kind: k}
		}
		out = append(out, st)
	}
	return out, nil
}

// Credentials are one person's opened connections: kind -> field -> value. Nothing prints them.
type Credentials struct {
	Email  string
	Fields map[string]map[string]string
	// Expired is set by Resolve when the GitHub sign-in could not be refreshed and was left out.
	Expired bool
}

// Has says whether the person connected the kind.
func (c Credentials) Has(kind string) bool { return len(c.Fields[kind]) > 0 }

// Get is one field of one kind.
func (c Credentials) Get(kind, field string) string { return c.Fields[kind][field] }

// String and GoString keep a credential out of any log line that formats it.
func (c Credentials) String() string   { return "Credentials(" + c.Email + ")" }
func (c Credentials) GoString() string { return c.String() }

// Load opens every connection the person has. The GitHub token is returned as stored: use GitHubToken for one that
// is refreshed first. A connection that cannot be opened (another master key) is an error, not a missing one.
func (s Store) Load(email string) (Credentials, error) {
	email = normalize(email)
	out := Credentials{Email: email, Fields: map[string]map[string]string{}}
	for _, k := range Kinds {
		r, ok, err := s.read(email, k)
		if err != nil {
			return Credentials{}, err
		}
		if !ok {
			continue
		}
		c, err := s.open(email, k, r)
		if err != nil {
			return Credentials{}, err
		}
		out.Fields[k] = c
	}
	return out, nil
}

// Grant is a reference to the person a run is for (a person with no account gets a reference that redeems to no one). Reference is a random value that names no secret and no email; the
// database row it hashes to does. A grant lives for ttl.
func (s Store) Grant(email, requestID string, ttl time.Duration) (string, error) {
	email = normalize(email)
	if email == "" {
		return "", fmt.Errorf("%w: a run needs the person it runs for", ErrBadInput)
	}
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	ref := "rc_" + base64.RawURLEncoding.EncodeToString(b)
	now := s.now().UTC()
	_, err := s.Home.DB.Batch(s.ctx(),
		db.Idem(`DELETE FROM run_credentials WHERE expires_at < $1::timestamptz`, now),
		db.Idem(`INSERT INTO run_credentials (ref_hash, email, request_id, expires_at)
SELECT $1::text, email, $3::text, $4::timestamptz FROM users WHERE email = $2::text`,
			refHash(ref), email, requestID, now.Add(ttl)))
	return ref, err
}

func refHash(ref string) string {
	sum := sha256.Sum256([]byte("run-credentials:" + ref))
	return hex.EncodeToString(sum[:])
}

// Redeem is the person a live grant names.
func (s Store) Redeem(ref string) (string, bool, error) {
	if !strings.HasPrefix(ref, "rc_") {
		return "", false, nil
	}
	res, err := s.Home.DB.Query(s.ctx(), `SELECT email FROM run_credentials WHERE ref_hash = $1 AND expires_at >= $2::timestamptz`,
		refHash(ref), s.now().UTC())
	if err != nil || res.Len() == 0 {
		return "", false, err
	}
	var email string
	return email, true, res.Row(0).Scan(&email)
}
