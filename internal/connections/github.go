package connections

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RefreshMargin is how long before a GitHub token expires GitHubToken refreshes it: a run of a few hours then never
// meets an expired token halfway.
const RefreshMargin = time.Hour

const (
	defaultTokenURL = "https://github.com/login/oauth/access_token"
	maxTokenBody    = 1 << 20
)

// GitHubApp is the GitHub App's own credentials, needed to refresh a user's token. The URL is GitHub's unless a test
// points it at a fake.
type GitHubApp struct {
	ClientID     string
	ClientSecret string
	TokenURL     string
	HTTP         *http.Client
}

// GitHubAppFromEnv reads T12_GITHUB_CLIENT_ID and T12_GITHUB_CLIENT_SECRET, the same pair sign-in uses.
func GitHubAppFromEnv(getenv func(string) string) GitHubApp {
	return GitHubApp{ClientID: strings.TrimSpace(getenv("T12_GITHUB_CLIENT_ID")), ClientSecret: strings.TrimSpace(getenv("T12_GITHUB_CLIENT_SECRET"))}
}

// GitHubAppInstallURL is the GitHub page that installs the factory's App on an account, named by slug or else by
// T12_GITHUB_APP_SLUG; "" when neither names it.
func GitHubAppInstallURL(slug string, getenv func(string) string) string {
	if slug = cmp.Or(strings.TrimSpace(slug), strings.TrimSpace(getenv("T12_GITHUB_APP_SLUG"))); slug == "" {
		return ""
	}
	return "https://github.com/apps/" + url.PathEscape(slug) + "/installations/new"
}

// Enabled says whether the app can refresh tokens.
func (a GitHubApp) Enabled() bool { return a.ClientID != "" && a.ClientSecret != "" }

// GitHubToken is what GitHub's token endpoint returns for a user-to-server token. A token of an App without
// expiring user tokens has no refresh token and no ExpiresIn.
type GitHubToken struct {
	AccessToken      string
	RefreshToken     string
	ExpiresIn        int64
	RefreshExpiresIn int64
}

// SaveGitHub stores the person's GitHub sign-in token.
func (s Store) SaveGitHub(email, login string, t GitHubToken) error {
	if t.AccessToken == "" {
		return fmt.Errorf("%w: GitHub gave no access token", ErrBadInput)
	}
	now := s.now()
	fields := map[string]string{FieldAccessToken: t.AccessToken, FieldRefreshToken: t.RefreshToken}
	var exp time.Time
	if t.ExpiresIn > 0 {
		exp = now.Add(time.Duration(t.ExpiresIn) * time.Second)
		fields[FieldExpiresAt] = strconv.FormatInt(exp.Unix(), 10)
	}
	if t.RefreshExpiresIn > 0 {
		fields[FieldRefreshExpiry] = strconv.FormatInt(now.Add(time.Duration(t.RefreshExpiresIn)*time.Second).Unix(), 10)
	}
	return s.Save(email, GitHub, fields, login, exp)
}

func (a GitHubApp) refresh(ctx context.Context, refreshToken string) (GitHubToken, error) {
	form := url.Values{
		"client_id": {a.ClientID}, "client_secret": {a.ClientSecret},
		"grant_type": {"refresh_token"}, "refresh_token": {refreshToken},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(cmp.Or(a.TokenURL, defaultTokenURL), "/"), strings.NewReader(form.Encode()))
	if err != nil {
		return GitHubToken{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "turbo-12f-connections")
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return GitHubToken{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxTokenBody))
	if err != nil {
		return GitHubToken{}, err
	}
	var out struct {
		AccessToken      string `json:"access_token"`
		RefreshToken     string `json:"refresh_token"`
		ExpiresIn        int64  `json:"expires_in"`
		RefreshExpiresIn int64  `json:"refresh_token_expires_in"`
		Error            string `json:"error"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		// The body may hold a token: report the status only.
		return GitHubToken{}, fmt.Errorf("GitHub token refresh: HTTP %d, unreadable answer", resp.StatusCode)
	}
	if out.Error != "" || out.AccessToken == "" {
		if out.Error == "bad_refresh_token" || out.Error == "invalid_grant" {
			return GitHubToken{}, ErrReconnect
		}
		return GitHubToken{}, fmt.Errorf("GitHub token refresh refused: %s", cmp.Or(out.Error, "no access token"))
	}
	return GitHubToken{AccessToken: out.AccessToken, RefreshToken: out.RefreshToken, ExpiresIn: out.ExpiresIn, RefreshExpiresIn: out.RefreshExpiresIn}, nil
}

// GitHubToken is the person's GitHub access token, refreshed first when it expires within RefreshMargin. A person
// with no GitHub connection gets a *NotConnectedError; one whose refresh token no longer works gets ErrReconnect.
// Two callers refreshing at once is safe: the replace only succeeds on the row both read, and the loser takes the
// winner's token (a refresh token works once).
func (s Store) GitHubToken(ctx context.Context, email string, app GitHubApp) (string, error) {
	email = normalize(email)
	for range 3 {
		r, ok, err := s.read(email, GitHub)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", &NotConnectedError{Kind: GitHub}
		}
		c, err := s.open(email, GitHub, r)
		if err != nil {
			return "", err
		}
		exp, _ := strconv.ParseInt(c[FieldExpiresAt], 10, 64)
		if exp == 0 || time.Unix(exp, 0).After(s.now().Add(RefreshMargin)) {
			return c[FieldAccessToken], nil
		}
		if c[FieldRefreshToken] == "" || !app.Enabled() {
			if time.Unix(exp, 0).After(s.now()) {
				return c[FieldAccessToken], nil
			}
			return "", ErrReconnect
		}
		if rexp, _ := strconv.ParseInt(c[FieldRefreshExpiry], 10, 64); rexp > 0 && !time.Unix(rexp, 0).After(s.now()) {
			return "", ErrReconnect
		}
		t, err := app.refresh(ctx, c[FieldRefreshToken])
		if err != nil {
			if errors.Is(err, ErrReconnect) {
				// Another caller may have refreshed first, which spent this refresh token.
				if again, ok, rerr := s.read(email, GitHub); rerr == nil && ok && again.cipher != r.cipher {
					continue
				}
			}
			return "", err
		}
		fields := map[string]string{FieldAccessToken: t.AccessToken, FieldRefreshToken: t.RefreshToken}
		var newExp time.Time
		if t.ExpiresIn > 0 {
			newExp = s.now().Add(time.Duration(t.ExpiresIn) * time.Second)
			fields[FieldExpiresAt] = strconv.FormatInt(newExp.Unix(), 10)
		}
		if t.RefreshExpiresIn > 0 {
			fields[FieldRefreshExpiry] = strconv.FormatInt(s.now().Add(time.Duration(t.RefreshExpiresIn)*time.Second).Unix(), 10)
		}
		raw, err := json.Marshal(credential(fields))
		if err != nil {
			return "", err
		}
		nonce, ct, err := s.seal.Seal(aad(email, GitHub), raw)
		if err != nil {
			return "", err
		}
		res, err := s.Home.DB.Exec(s.ctx(), `UPDATE user_connections SET nonce = $3::text, cipher = $4::text, expires_at = $5::timestamptz,
updated_at = $6::timestamptz WHERE email = $1::text AND kind = $2::text AND cipher = $7::text`, email, GitHub, nonce, ct, nullTime(newExp), s.now().UTC(), r.cipher)
		if err != nil {
			return "", err
		}
		if res.Affected == 0 {
			continue
		}
		return t.AccessToken, nil
	}
	return "", errors.New("GitHub token refresh kept racing; retry")
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UTC()
}

// githubNeedsReconnect says, without calling GitHub, whether the stored sign-in is past saving: its token has
// expired and there is no refresh token left to renew it.
func (s Store) githubNeedsReconnect(email string, r row) bool {
	c, err := s.open(email, GitHub, r)
	if err != nil {
		return false
	}
	exp, _ := strconv.ParseInt(c[FieldExpiresAt], 10, 64)
	if exp == 0 || time.Unix(exp, 0).After(s.now()) {
		return false
	}
	rexp, _ := strconv.ParseInt(c[FieldRefreshExpiry], 10, 64)
	return c[FieldRefreshToken] == "" || (rexp > 0 && !time.Unix(rexp, 0).After(s.now()))
}
