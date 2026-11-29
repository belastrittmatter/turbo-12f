package db

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// A process that has no network (the t12 that t12-container runs with `--network none`) cannot reach Neon. Its
// host side runs a Broker: the process talks to a unix socket (EnvBroker), the broker forwards each SQL request to
// Neon over HTTPS and adds the connection string, so the credentials never enter the container. The broker is the
// host reading and writing state on the container's behalf; it lives as long as the container runs.

// EnvBroker names the unix socket a process without a network uses instead of DATABASE_URL.
const EnvBroker = "T12_DB_BROKER"

// brokerURL is the placeholder connection string a client behind a broker sends; the broker replaces it.
const brokerURL = "postgres://broker@t12-broker/t12"

// brokerHost is the host name of requests that go over the socket.
const brokerHost = "t12-broker"

// maxBrokerBody bounds one request (Neon's own limit is 64 MB).
const maxBrokerBody = 64 << 20

// forwardedHeaders are the request headers the broker passes on; everything else (above all the connection
// string) is the broker's own.
var forwardedHeaders = []string{"Content-Type", "Neon-Raw-Text-Output", "Neon-Array-Mode", "Neon-Batch-Isolation-Level", "Neon-Batch-Read-Only"}

// Broker forwards SQL requests to the database cfg names.
type Broker struct {
	cfg  Config
	http *http.Client
}

// NewBroker builds a broker for cfg (URL required), the connection the host itself would use.
func NewBroker(cfg Config) (*Broker, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	return &Broker{cfg: cfg, http: &http.Client{Timeout: 2 * cfg.Timeout}}, nil
}

// BrokerFromEnv is NewBroker for DATABASE_URL, forwarding to T12_DB_ENDPOINT when that is set.
func BrokerFromEnv() (*Broker, error) {
	endpoint, err := EndpointFromEnv()
	if err != nil {
		return nil, err
	}
	return NewBroker(Config{URL: os.Getenv(EnvURL), Endpoint: endpoint})
}

// ServeHTTP forwards POST /sql and refuses everything else.
func (b *Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/sql" || r.Method != http.MethodPost {
		http.Error(w, "the database broker forwards POST /sql only", http.StatusNotFound)
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxBrokerBody)
	up, err := http.NewRequestWithContext(r.Context(), http.MethodPost, b.cfg.Endpoint, body)
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	for _, h := range forwardedHeaders {
		if v := r.Header.Get(h); v != "" {
			up.Header.Set(h, v)
		}
	}
	up.Header.Set("Neon-Connection-String", b.cfg.URL)
	resp, err := b.http.Do(up)
	if err != nil {
		// The cause stays out of the message: it can carry the upstream URL.
		http.Error(w, `{"message":"the database broker could not reach the database"}`, http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// Serve listens on a socket named db.sock in a fresh private folder, answers until stop is called, and returns the
// folder. The folder is what a container mounts; the socket path is EnvBroker's value inside it.
func (b *Broker) Serve() (dir string, stop func(), err error) {
	dir, err = os.MkdirTemp("", "t12-broker-")
	if err != nil {
		return "", nil, err
	}
	l, err := net.Listen("unix", filepath.Join(dir, "db.sock"))
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}
	srv := &http.Server{Handler: b, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintf(os.Stderr, "t12 db broker: %v\n", err)
		}
	}()
	return dir, func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		<-done
		_ = os.RemoveAll(dir)
	}, nil
}

// BrokerSocket is the socket of the folder Serve returned.
func BrokerSocket(dir string) string { return filepath.Join(dir, "db.sock") }
