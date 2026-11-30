package ui

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

// Your connections: each person's own GitHub, agy, omp and Claude credentials. They are sealed per person; the page
// shows whether each is connected, never the credential. GitHub comes from signing in with GitHub (the link flow of
// github_signin.go); the others are pasted here.

type connectionView struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	Label     string `json:"label,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
	ExpiresAt string `json:"expiresAt,omitempty"`
	Reconnect bool   `json:"reconnect,omitempty"`
}

type connectionsPage struct {
	Connections []connectionView `json:"connections"`
	// GitHubSignIn is whether this factory has a GitHub App, so the page can start the GitHub connection.
	GitHubSignIn bool `json:"githubSignIn"`
	// Sealing is whether the factory has the key that seals connections; without it nothing can be saved.
	Sealing bool `json:"sealing"`
	// Shared is whether the Operator lets runs fall back to the factory's own credentials.
	Shared bool `json:"shared"`
}

const maxConnectionBody = connections.MaxValueBytes*2 + 4096

func (s *Server) connectionsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	list, err := connections.Open(s.Home).List(v.User.Email)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := connectionsPage{Connections: make([]connectionView, 0, len(list)), GitHubSignIn: s.GitHub.enabled(), Shared: connections.SharedAllowed()}
	_, keyErr := projectenv.ParseKey(os.Getenv(projectenv.KeyEnv))
	page.Sealing = keyErr == nil
	for _, st := range list {
		page.Connections = append(page.Connections, connectionView{Kind: st.Kind, Name: connections.Title(st.Kind), Connected: st.Connected,
			Label: st.Label, UpdatedAt: st.UpdatedAt, ExpiresAt: st.ExpiresAt, Reconnect: st.Reconnect})
	}
	writeJSON(w, http.StatusOK, page)
}

// agyToken accepts the token file as it is or as the base64 of it (what `base64 -w0` prints), and returns the file.
func agyToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, "{ \n") {
		return raw
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return raw
}

// connectionFields reads the form a kind is pasted in. GitHub is not pasted: it comes from signing in with GitHub.
func connectionFields(kind string, r *http.Request) (map[string]string, error) {
	switch kind {
	case connections.Agy:
		return map[string]string{connections.FieldOAuthToken: agyToken(r.PostFormValue("token")), connections.FieldScope: agyToken(r.PostFormValue("scope"))}, nil
	case connections.Omp:
		raw := strings.TrimSpace(r.PostFormValue("authJson"))
		var obj map[string]any
		if json.Unmarshal([]byte(raw), &obj) != nil || len(obj) == 0 {
			return nil, errors.New("paste the contents of omp's auth.json: it is a JSON object")
		}
		return map[string]string{connections.FieldAuthJSON: raw}, nil
	case connections.Claude:
		key := strings.TrimSpace(r.PostFormValue("apiKey"))
		if len(key) < 20 || strings.ContainsAny(key, " \n\t") {
			return nil, errors.New("paste your Anthropic API key (it starts with sk-ant-)")
		}
		return map[string]string{connections.FieldAPIKey: key}, nil
	}
	return nil, errors.New("GitHub is connected by signing in with GitHub")
}

func (s *Server) connectionSave(w http.ResponseWriter, r *http.Request, v viewer) {
	kind := r.PathValue("kind")
	r.Body = http.MaxBytesReader(w, r.Body, maxConnectionBody)
	if err := r.ParseForm(); err != nil {
		deny(w, http.StatusBadRequest, "could not read form")
		return
	}
	vals, err := connectionFields(kind, r)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := connections.Open(s.Home).Save(v.User.Email, kind, vals, "", time.Time{}); err != nil {
		s.denyConnection(w, err)
		return
	}
	okJSON(w, fields{"notice": connections.Title(kind) + " is connected to your account."})
}

func (s *Server) connectionRemove(w http.ResponseWriter, r *http.Request, v viewer) {
	kind := r.PathValue("kind")
	if !slices.Contains(connections.Kinds, kind) {
		notFound(w)
		return
	}
	if _, err := connections.Open(s.Home).Delete(v.User.Email, kind); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"notice": connections.Title(kind) + " is disconnected from your account."})
}

func (s *Server) denyConnection(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, projectenv.ErrNoKey):
		deny(w, http.StatusServiceUnavailable, "this factory has no key to seal connections with (T12_PROJECT_ENV_KEY); ask the Operator")
	case errors.Is(err, connections.ErrBadInput):
		deny(w, http.StatusBadRequest, err.Error())
	default:
		s.fail(w, err)
	}
}
