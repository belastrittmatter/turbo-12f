package ui

import (
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
)

// Sign in with GitHub: one GitHub App for the whole factory (production, staging and local). The browser goes to
// GitHub with a random state and a PKCE challenge, comes back to githubCallbackPath, and the factory trades the code
// for a token only to read who the person is. The token is dropped before the response is written.

const (
	// githubReturnCookie remembers that a link started on the Connections page: the person comes back there.
	githubReturnCookie = "t12_gh_return"
	githubCallbackPath = "/api/signin/github/callback"
	githubCookieName   = "t12_gh_oauth"
	githubCookiePath   = "/api/signin/github"
	githubMaxBody      = 1 << 20
	githubTimeout      = 10 * time.Second

	defaultGitHubAuthorizeURL = "https://github.com/login/oauth/authorize"
	defaultGitHubTokenURL     = "https://github.com/login/oauth/access_token"
	defaultGitHubAPIURL       = "https://api.github.com"
)

// GitHubOAuth is the GitHub App's credentials. The URLs are GitHub's own unless a test points them at a fake.
type GitHubOAuth struct {
	ClientID     string
	ClientSecret string
	AuthorizeURL string
	TokenURL     string
	APIURL       string
	HTTP         *http.Client
}

// GitHubOAuthFromEnv reads T12_GITHUB_CLIENT_ID and T12_GITHUB_CLIENT_SECRET. It returns nil unless both are set:
// sign-in with GitHub is off then and the button stays hidden.
func GitHubOAuthFromEnv(getenv func(string) string) *GitHubOAuth {
	g := &GitHubOAuth{ClientID: strings.TrimSpace(getenv("T12_GITHUB_CLIENT_ID")), ClientSecret: strings.TrimSpace(getenv("T12_GITHUB_CLIENT_SECRET"))}
	if !g.enabled() {
		return nil
	}
	return g
}

func (g *GitHubOAuth) enabled() bool { return g != nil && g.ClientID != "" && g.ClientSecret != "" }

func (g *GitHubOAuth) endpoint(set, def string) string {
	return strings.TrimRight(cmp.Or(strings.TrimSpace(set), def), "/")
}

func (g *GitHubOAuth) client() *http.Client {
	if g.HTTP != nil {
		return g.HTTP
	}
	return &http.Client{Timeout: githubTimeout}
}

func (s *Server) githubRedirectURI() string {
	return strings.TrimRight(s.BaseURL, "/") + githubCallbackPath
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (g *GitHubOAuth) authorizeURL(redirectURI, state, verifier string, link bool) string {
	q := url.Values{
		"client_id":             {g.ClientID},
		"redirect_uri":          {redirectURI},
		"state":                 {state},
		"code_challenge":        {pkceChallenge(verifier)},
		"code_challenge_method": {"S256"},
	}
	if link {
		q.Set("prompt", "select_account")
	}
	return g.endpoint(g.AuthorizeURL, defaultGitHubAuthorizeURL) + "?" + q.Encode()
}

func (g *GitHubOAuth) do(ctx context.Context, req *http.Request, out any) error {
	req = req.WithContext(ctx)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "turbo-12f-signin")
	resp, err := g.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, githubMaxBody))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: HTTP %d", req.Method, req.URL.Path, resp.StatusCode)
	}
	return json.Unmarshal(body, out)
}

// exchange trades the authorization code (with the PKCE verifier) for a user access token (and, when the App has
// expiring user tokens, its refresh token).
func (g *GitHubOAuth) exchange(ctx context.Context, code, redirectURI, verifier string) (connections.GitHubToken, error) {
	form := url.Values{
		"client_id":     {g.ClientID},
		"client_secret": {g.ClientSecret},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	req, err := http.NewRequest(http.MethodPost, g.endpoint(g.TokenURL, defaultGitHubTokenURL), strings.NewReader(form.Encode()))
	if err != nil {
		return connections.GitHubToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var out struct {
		AccessToken      string `json:"access_token"`
		RefreshToken     string `json:"refresh_token"`
		ExpiresIn        int64  `json:"expires_in"`
		RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
		Error            string `json:"error"`
	}
	if err := g.do(ctx, req, &out); err != nil {
		return connections.GitHubToken{}, err
	}
	if out.Error != "" || out.AccessToken == "" {
		return connections.GitHubToken{}, fmt.Errorf("token exchange refused: %s", cmp.Or(out.Error, "no access token"))
	}
	return connections.GitHubToken{AccessToken: out.AccessToken, RefreshToken: out.RefreshToken, ExpiresIn: out.ExpiresIn, RefreshExpiresIn: out.RefreshExpiresIn}, nil
}

func (g *GitHubOAuth) get(ctx context.Context, token, path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, g.endpoint(g.APIURL, defaultGitHubAPIURL)+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	return g.do(ctx, req, out)
}

// identity reads the numeric id and login; withEmails also reads the verified addresses, primary first.
func (g *GitHubOAuth) identity(ctx context.Context, token string, withEmails bool) (access.GitHubIdentity, error) {
	var u struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
	}
	if err := g.get(ctx, token, "/user", &u); err != nil {
		return access.GitHubIdentity{}, err
	}
	if u.ID <= 0 {
		return access.GitHubIdentity{}, errors.New("GET /user: no user id")
	}
	id := access.GitHubIdentity{ID: u.ID, Login: u.Login}
	if !withEmails {
		return id, nil
	}
	var list []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if err := g.get(ctx, token, "/user/emails?per_page=100", &list); err != nil {
		return access.GitHubIdentity{}, err
	}
	for _, primary := range []bool{true, false} {
		for _, e := range list {
			if e.Verified && e.Primary == primary {
				id.Emails = append(id.Emails, e.Email)
			}
		}
	}
	return id, nil
}

func (s *Server) githubCookie(w http.ResponseWriter, state string) {
	c := &http.Cookie{Name: githubCookieName, Value: state, Path: githubCookiePath, HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode}
	if state == "" {
		c.MaxAge = -1
	} else {
		c.MaxAge = int(access.GitHubStateTTL / time.Second)
	}
	http.SetCookie(w, c)
}

// githubReturn sends the browser back into the app with the outcome as a plain code the page words for the person:
// to Settings → Security after a link, to the sign-in page otherwise.
func githubReturn(w http.ResponseWriter, r *http.Request, link bool, code string) {
	target := "/signin"
	if link {
		target = "/settings?tab=security"
		if c, err := r.Cookie(githubReturnCookie); err == nil && c.Value == "connections" {
			target = "/connections"
			http.SetCookie(w, &http.Cookie{Name: githubReturnCookie, Path: githubCookiePath, MaxAge: -1})
		}
	}
	if code != "" {
		sep := "?"
		if strings.Contains(target, "?") {
			sep = "&"
		}
		target += sep + "github=" + url.QueryEscape(code)
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) sessionUser(r *http.Request) (access.User, bool, error) {
	c, err := r.Cookie(CookieName)
	if err != nil {
		return access.User{}, false, nil
	}
	return s.Access.User(c.Value)
}

// githubStart begins either flow. intent=link needs a live session and ties the GitHub account to it; without
// intent it signs in.
func (s *Server) githubStart(w http.ResponseWriter, r *http.Request) {
	link := r.URL.Query().Get("intent") == "link"
	if !s.GitHub.enabled() {
		githubReturn(w, r, false, "unavailable")
		return
	}
	intent, email := access.GitHubIntentSignIn, ""
	if link {
		u, ok, err := s.sessionUser(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !ok {
			githubReturn(w, r, false, "session")
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			githubReturn(w, r, true, "state")
			return
		}
		intent, email = access.GitHubIntentLink, u.Email
		if r.URL.Query().Get("return") == "connections" {
			http.SetCookie(w, &http.Cookie{Name: githubReturnCookie, Value: "connections", Path: githubCookiePath, HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode, MaxAge: int(access.GitHubStateTTL / time.Second)})
		}
	}
	state, verifier, err := s.Access.BeginGitHub(intent, email)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.githubCookie(w, state)
	http.Redirect(w, r, s.GitHub.authorizeURL(s.githubRedirectURI(), state, verifier, link), http.StatusFound)
}

func (s *Server) githubCallback(w http.ResponseWriter, r *http.Request) {
	s.githubCookie(w, "")
	q := r.URL.Query()
	state := q.Get("state")
	_, hasSession, _ := s.sessionUser(r)
	if !s.GitHub.enabled() {
		githubReturn(w, r, false, "unavailable")
		return
	}
	c, err := r.Cookie(githubCookieName)
	if err != nil || state == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		githubReturn(w, r, hasSession, "state")
		return
	}
	pend, ok, err := s.Access.TakeGitHub(state)
	if err != nil {
		s.fail(w, err)
		return
	}
	link := pend.Intent == access.GitHubIntentLink
	if !ok {
		githubReturn(w, r, link || hasSession, "state")
		return
	}
	if e := q.Get("error"); e != "" {
		code := "failed"
		if e == "access_denied" {
			code = "denied"
		}
		githubReturn(w, r, link, code)
		return
	}
	code := q.Get("code")
	if code == "" {
		githubReturn(w, r, link, "failed")
		return
	}
	var by access.User
	if link {
		u, signed, err := s.sessionUser(r)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !signed || u.Email != pend.Email {
			githubReturn(w, r, false, "session")
			return
		}
		by = u
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*githubTimeout)
	defer cancel()
	token, err := s.GitHub.exchange(ctx, code, s.githubRedirectURI(), pend.Verifier)
	var id access.GitHubIdentity
	if err == nil {
		id, err = s.GitHub.identity(ctx, token.AccessToken, !link)
	}
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: github sign-in: %v\n", err)
		githubReturn(w, r, link, "failed")
		return
	}
	if link {
		if err := s.Access.LinkGitHub(by, id); err != nil {
			githubReturn(w, r, true, githubErrorCode(err))
			return
		}
		s.keepGitHubToken(by.Email, id.Login, token)
		githubReturn(w, r, true, "linked")
		return
	}
	sid, err := s.Access.SignInGitHub(id, access.SignUpOptions{FirstOperator: s.firstSignUp(r)})
	if err != nil {
		code := githubErrorCode(err)
		if code == "failed" {
			fmt.Fprintf(s.Log, "t12 ui: github sign-in: %v\n", err)
		}
		githubReturn(w, r, false, code)
		return
	}
	if u, ok, _ := s.Access.User(sid); ok {
		s.keepGitHubToken(u.Email, id.Login, token)
	}
	s.setTailscaleOptOut(w, false)
	s.setCookie(w, sid)
	http.Redirect(w, r, "/", http.StatusFound)
}

// keepGitHubToken stores the GitHub token of a sign-in or link as the person's own GitHub connection: runs for them
// push, open pull requests and create repositories as themselves. It never blocks the sign-in: a factory without a
// sealing key simply has no connection to show, and the person is told on the Connections page.
func (s *Server) keepGitHubToken(email, login string, token connections.GitHubToken) {
	if err := connections.Open(s.Home).SaveGitHub(email, login, token); err != nil {
		fmt.Fprintf(s.Log, "t12 ui: github connection not saved: %v\n", err)
	}
}

func githubErrorCode(err error) string {
	switch {
	case errors.Is(err, access.ErrGitHubClaimed):
		return "claimed"
	case errors.Is(err, access.ErrGitHubOther):
		return "other"
	case errors.Is(err, access.ErrGitHubNoEmail), errors.Is(err, access.ErrBadEmail):
		return "no_email"
	}
	return "failed"
}

func (s *Server) disconnectGitHub(w http.ResponseWriter, r *http.Request, v viewer) {
	if err := s.Access.UnlinkGitHub(v.User, s.Mail != nil); err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	okJSON(w, fields{"notice": "Disconnected GitHub from " + v.User.Email + "."})
}
