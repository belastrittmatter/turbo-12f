package db

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const EnvURL = "DATABASE_URL"

var ErrNoDatabaseURL = errors.New("DATABASE_URL is not set: the factory keeps all state in Neon Postgres and has no local mode; set DATABASE_URL to the pooled Neon connection string")

type Config struct {
	URL      string
	Endpoint string
	Schema   string
	Timeout  time.Duration
	Retries  int
	Backoff  time.Duration
	Logger   *slog.Logger
	// Objects is the bucket new blobs go to (objects.go); nil keeps them in blob_chunks. A unix:// endpoint (a
	// broker) always gets the broker's.
	Objects ObjectStore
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
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return c, errors.New("db: connection string is not a postgres:// URL with a host")
	}
	if c.Endpoint == "" {
		c.Endpoint = "https://" + u.Host + "/sql"
	} else if err := checkEndpoint(c.Endpoint); err != nil {
		return c, err
	}
	return c, nil
}

func checkEndpoint(endpoint string) error {
	if p, ok := strings.CutPrefix(endpoint, "unix://"); ok {
		if p == "" {
			return errors.New("db: unix:// endpoint has no socket path")
		}
		return nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return fmt.Errorf("db: endpoint %q is not an http(s):// or unix:// URL", endpoint)
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if ip := net.ParseIP(host); strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback()) {
			return nil
		}
		return fmt.Errorf("db: endpoint %q is plain http to a host that is not loopback; the connection string would cross the network in the clear (use https)", endpoint)
	}
	return fmt.Errorf("db: endpoint %q has scheme %q: want https, http to loopback, or unix", endpoint, u.Scheme)
}

const EnvEndpoint = "T12_DB_ENDPOINT"

func EndpointFromEnv() (string, error) {
	raw := strings.TrimSpace(os.Getenv(EnvEndpoint))
	if raw == "" {
		return "", nil
	}
	if err := checkEndpoint(raw); err != nil {
		return "", fmt.Errorf("%s: %w", EnvEndpoint, err)
	}
	if !strings.HasPrefix(raw, "unix://") {
		if u, _ := url.Parse(raw); u.Path == "" || u.Path == "/" {
			u.Path = "/sql"
			raw = u.String()
		}
	}
	return raw, nil
}

const EnvTestSchema = "T12_TEST_DB_SCHEMA"

func FromEnv() (*Client, error) {
	if sock := os.Getenv(EnvBroker); sock != "" {
		c, err := New(Config{URL: brokerURL, Endpoint: "unix://" + sock, Schema: os.Getenv(EnvTestSchema)})
		if err == nil {
			if _, serr := os.Stat(filepath.Join(filepath.Dir(sock), brokerBlobsMarker)); serr == nil {
				c = c.WithObjects(brokerObjects{http: c.http})
			}
		}
		return c, err
	}
	endpoint, err := EndpointFromEnv()
	if err != nil {
		return nil, err
	}
	objects, err := ObjectsFromEnv()
	if err != nil {
		return nil, err
	}
	return New(Config{URL: os.Getenv(EnvURL), Endpoint: endpoint, Schema: os.Getenv(EnvTestSchema), Objects: objects})
}
