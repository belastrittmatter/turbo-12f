package ui

import (
	"context"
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

type connectionPart struct {
	Field string `json:"field"`
	Title string `json:"title"`
}

type connectionView struct {
	Kind       string           `json:"kind"`
	Name       string           `json:"name"`
	Connected  bool             `json:"connected"`
	Label      string           `json:"label,omitempty"`
	Provides   []connectionPart `json:"provides,omitempty"`
	UpdatedAt  string           `json:"updatedAt,omitempty"`
	ExpiresAt  string           `json:"expiresAt,omitempty"`
	LastUsedAt string           `json:"lastUsedAt,omitempty"`
	Reconnect  bool             `json:"reconnect,omitempty"`
	// Licence is whose entitlement agy runs on: the personal Google account, a Google Cloud project, or a Gemini API key.
	Licence string `json:"licence,omitempty"`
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

type connectionTestResponse struct {
	Results []connections.TestResult `json:"results"`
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
		cv := connectionView{Kind: st.Kind, Name: connections.Title(st.Kind), Connected: st.Connected,
			Label: st.Label, UpdatedAt: st.UpdatedAt, ExpiresAt: st.ExpiresAt, LastUsedAt: st.LastUsedAt, Reconnect: st.Reconnect, Licence: st.Licence}
		for _, f := range st.Provides {
			cv.Provides = append(cv.Provides, connectionPart{Field: f, Title: connections.FieldTitle(f)})
		}
		page.Connections = append(page.Connections, cv)
	}
	writeJSON(w, http.StatusOK, page)
}

// fileValue is a pasted or chosen file credential as it is stored: base64 of the file's bytes. A chosen file arrives
// already encoded (file); pasted text is encoded here unless it already is base64, the way `base64 -w0` prints it.
func fileValue(file, text string) (string, error) {
	file = strings.TrimSpace(file)
	if file != "" {
		if b, err := base64.StdEncoding.DecodeString(file); err != nil || len(b) == 0 {
			return "", errors.New("that file could not be read; choose it again")
		}
		return file, nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", nil
	}
	if !strings.ContainsAny(text, "{} \n\t\"") {
		if b, err := base64.StdEncoding.DecodeString(text); err == nil && len(b) > 0 {
			return text, nil
		}
	}
	return base64.StdEncoding.EncodeToString([]byte(text)), nil
}

// apiKey checks a pasted key's shape, never its value: no spaces, long enough to be one.
func apiKey(raw, name string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" {
		return "", nil
	}
	if len(key) < 20 || strings.ContainsAny(key, " \n\t") {
		return "", errors.New("that does not look like " + name + ": paste the key on its own, with no spaces")
	}
	return key, nil
}

// connectionFields reads the form a kind is saved from. GitHub is not pasted: it comes from signing in with GitHub.
// agy is one way or the other (a Gemini API key or a Google sign-in file, with or without a Google Cloud project to
// run it under) and replaces what it had; a Google Cloud project alone changes the project of the sign-in it already
// has. omp adds to what it had, so a second key does not cost the first.
func connectionFields(kind string, r *http.Request) (map[string]string, error) {
	switch kind {
	case connections.Agy:
		key, err := apiKey(r.PostFormValue("apiKey"), "a Gemini API key")
		if err != nil {
			return nil, err
		}
		token, err := fileValue(r.PostFormValue("tokenFile"), r.PostFormValue("token"))
		if err != nil {
			return nil, err
		}
		scope, err := fileValue(r.PostFormValue("scopeFile"), r.PostFormValue("scope"))
		if err != nil {
			return nil, err
		}
		project := strings.TrimSpace(r.PostFormValue("gcpProject"))
		location := strings.TrimSpace(r.PostFormValue("gcpLocation"))
		if key == "" && token == "" && project == "" {
			return nil, errors.New("add a Gemini API key, or choose your Google sign-in file")
		}
		if key != "" && token != "" {
			return nil, errors.New("use either the API key or the sign-in file, not both")
		}
		if key != "" && project != "" {
			return nil, errors.New("a Google Cloud project goes with a Google sign-in, not with an API key")
		}
		if project == "" && location != "" {
			return nil, errors.New("give the Google Cloud project that location belongs to")
		}
		if project != "" && location == "" {
			location = connections.DefaultGCPLocation
		}
		return map[string]string{connections.FieldGeminiKey: key, connections.FieldOAuthToken: token, connections.FieldScope: scope, connections.FieldGCPProject: project, connections.FieldGCPLocation: location}, nil
	case connections.Omp:
		anthropic, err := apiKey(r.PostFormValue("anthropicKey"), "an Anthropic API key")
		if err != nil {
			return nil, err
		}
		openai, err := apiKey(r.PostFormValue("openaiKey"), "an OpenAI API key")
		if err != nil {
			return nil, err
		}
		auth := strings.TrimSpace(r.PostFormValue("authJson"))
		if auth != "" {
			var obj map[string]any
			if json.Unmarshal([]byte(auth), &obj) != nil || len(obj) == 0 {
				return nil, errors.New("that is not omp's sign-in file: it is a JSON object")
			}
		}
		if anthropic == "" && openai == "" && auth == "" {
			return nil, errors.New("add an Anthropic key, an OpenAI key or omp's sign-in file")
		}
		return map[string]string{connections.FieldAnthropicKey: anthropic, connections.FieldOpenAIKey: openai, connections.FieldAuthJSON: auth}, nil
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
	store := connections.Open(s.Home)
	if kind == connections.Omp || (kind == connections.Agy && vals[connections.FieldGeminiKey] == "" && vals[connections.FieldOAuthToken] == "") {
		err = store.Merge(v.User.Email, kind, vals)
	} else {
		err = store.Save(v.User.Email, kind, vals, "", time.Time{})
	}
	if err != nil {
		s.denyConnection(w, err)
		return
	}
	okJSON(w, fields{"notice": connections.Title(kind) + " is connected to your account."})
}

// connectionRemove disconnects a kind, or with part (one thing it holds, such as an OpenAI key) only that. It takes
// effect for the next run at once: runs read the connection when they start.
func (s *Server) connectionRemove(w http.ResponseWriter, r *http.Request, v viewer) {
	kind := r.PathValue("kind")
	if !slices.Contains(connections.Kinds, kind) {
		notFound(w)
		return
	}
	store := connections.Open(s.Home)
	if part := strings.TrimSpace(r.PostFormValue("part")); part != "" {
		if _, err := store.RemoveField(v.User.Email, kind, part); err != nil {
			s.denyConnection(w, err)
			return
		}
		okJSON(w, fields{"notice": connections.FieldTitle(part) + " is removed from your account."})
		return
	}
	if _, err := store.Delete(v.User.Email, kind); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w, fields{"notice": connections.Title(kind) + " is disconnected from your account."})
}

// connectionTest checks the person's connection with its provider without running anything.
func (s *Server) connectionTest(w http.ResponseWriter, r *http.Request, v viewer) {
	kind := r.PathValue("kind")
	if !slices.Contains(connections.Kinds, kind) {
		notFound(w)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	results, err := connections.Open(s.Home).Test(ctx, v.User.Email, kind, s.githubApp(), s.ConnVerifier)
	if err != nil {
		var nc *connections.NotConnectedError
		if errors.As(err, &nc) {
			deny(w, http.StatusConflict, err.Error())
			return
		}
		s.denyConnection(w, err)
		return
	}
	writeJSON(w, http.StatusOK, connectionTestResponse{Results: results})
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
