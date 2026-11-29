package db

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

// EnvURL names the variable holding the pooled Neon connection string every process uses.
const EnvURL = "DATABASE_URL"

// ErrNoDatabaseURL is returned when the connection string is not configured. The factory has no local
// fallback, so a process that cannot reach the database must stop at startup.
var ErrNoDatabaseURL = errors.New("DATABASE_URL is not set: the factory keeps all state in Neon Postgres and has no local mode; set DATABASE_URL to the pooled Neon connection string")

// Config configures a Client. The zero value of every field but URL is a sensible default.
type Config struct {
	// URL is a postgres:// connection string for a Neon endpoint. Required.
	URL string
	// Endpoint overrides the HTTPS SQL endpoint (default https://<host>/sql). Tests and proxies only.
	Endpoint string
	// Schema, when set, scopes every request to that Postgres schema (SET LOCAL search_path). Tests use it
	// to isolate themselves; production leaves it empty.
	Schema string
	// Timeout bounds one HTTP attempt (default 30s). The caller's context bounds the whole call.
	Timeout time.Duration
	// Retries is how many times a transient failure of an idempotent call is retried (default 3).
	Retries int
	// Backoff is the first retry delay, doubled each retry with jitter (default 100ms).
	Backoff time.Duration
	// Logger receives one Debug record per call (SQL text and timing, never parameters) and Warn on retry.
	// Default: slog.Default().
	Logger *slog.Logger
}

var schemaName = regexp.MustCompile(`^[a-z_][a-z0-9_]{0,62}$`)

func (c Config) withDefaults() (Config, error) {
	c.URL = strings.TrimSpace(c.URL)
	if c.URL == "" {
		return c, ErrNoDatabaseURL
	}
	if c.Timeout <= 0 {
		c.Timeout = 30 * time.Second
	}
	if c.Retries < 0 {
		c.Retries = 0
	} else if c.Retries == 0 {
		c.Retries = 3
	}
	if c.Backoff <= 0 {
		c.Backoff = 100 * time.Millisecond
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	if c.Schema != "" && !schemaName.MatchString(c.Schema) {
		return c, fmt.Errorf("db: bad schema name %q", c.Schema)
	}
	if c.Endpoint == "" {
		u, err := url.Parse(c.URL)
		if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
			return c, errors.New("db: connection string is not a postgres:// URL with a host")
		}
		c.Endpoint = "https://" + u.Host + "/sql"
	}
	return c, nil
}

// EnvTestSchema scopes every request of a process to one schema, so a test can start t12 as a child process on its
// own freshly migrated schema (dbtest) instead of the public one. Production leaves it unset.
const EnvTestSchema = "T12_TEST_DB_SCHEMA"

// FromEnv opens a Client on DATABASE_URL (scoped to T12_TEST_DB_SCHEMA when that is set). A process that has no
// network (t12 in t12-container) has T12_DB_BROKER instead: a unix socket where its host forwards the requests.
// A missing URL is ErrNoDatabaseURL.
func FromEnv() (*Client, error) {
	if sock := os.Getenv(EnvBroker); sock != "" {
		return New(Config{URL: brokerURL, Endpoint: "unix://" + sock, Schema: os.Getenv(EnvTestSchema)})
	}
	return New(Config{URL: os.Getenv(EnvURL), Schema: os.Getenv(EnvTestSchema)})
}
