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
	"strings"
	"time"
)

const EnvBroker = "T12_DB_BROKER"

const brokerURL = "postgres://broker@t12-broker/t12"

const brokerHost = "t12-broker"

// maxBrokerBody bounds one request (Neon's own limit is 64 MB).
const maxBrokerBody = 64 << 20

var forwardedHeaders = []string{"Content-Type", "Neon-Raw-Text-Output", "Neon-Array-Mode", "Neon-Batch-Isolation-Level", "Neon-Batch-Read-Only"}

type Broker struct {
	cfg     Config
	http    *http.Client
	objects ObjectStore
}

func NewBroker(cfg Config) (*Broker, error) {
	cfg, err := cfg.withDefaults()
	if err != nil {
		return nil, err
	}
	return &Broker{cfg: cfg, http: &http.Client{Timeout: 2 * cfg.Timeout}, objects: cfg.Objects}, nil
}

func BrokerFromEnv() (*Broker, error) {
	endpoint, err := EndpointFromEnv()
	if err != nil {
		return nil, err
	}
	objects, err := ObjectsFromEnv()
	if err != nil {
		return nil, err
	}
	return NewBroker(Config{URL: os.Getenv(EnvURL), Endpoint: endpoint, Objects: objects})
}

// brokerBlobsMarker is a file the broker puts beside its socket when it has a bucket: a client behind it then sends
// new blobs there too (FromEnv), and one behind a broker without keeps them in blob_chunks.
const brokerBlobsMarker = "blobs"

func (b *Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if sha, ok := strings.CutPrefix(r.URL.Path, "/blob/"); ok {
		b.serveBlob(w, r, sha)
		return
	}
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
	if b.objects != nil {
		if err := os.WriteFile(filepath.Join(dir, brokerBlobsMarker), nil, 0o644); err != nil {
			_ = l.Close()
			_ = os.RemoveAll(dir)
			return "", nil, err
		}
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

func BrokerSocket(dir string) string { return filepath.Join(dir, "db.sock") }
