package connections

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TestResult is the outcome of checking one thing a connection holds, without running anything. Verified says
// whether the provider itself answered: a sign-in file cannot be checked that way, so it is only looked over.
type TestResult struct {
	Field    string `json:"field"`
	Title    string `json:"title"`
	OK       bool   `json:"ok"`
	Verified bool   `json:"verified"`
	Message  string `json:"message"`
}

// Verifier is where a connection is checked. The URLs are the providers' own unless a test points them at a fake.
type Verifier struct {
	HTTP         *http.Client
	GitHubURL    string
	AnthropicURL string
	OpenAIURL    string
	GeminiURL    string
	// CloudflareURL and VercelURL are the hosting providers' APIs.
	CloudflareURL string
	VercelURL     string
}

func (v Verifier) client() *http.Client {
	if v.HTTP != nil {
		return v.HTTP
	}
	return &http.Client{Timeout: 10 * time.Second}
}

func base(set, def string) string {
	return strings.TrimRight(strings.TrimSpace(orDefault(set, def)), "/")
}

func orDefault(v, d string) string {
	if strings.TrimSpace(v) == "" {
		return d
	}
	return v
}

// ask is one GET to a provider with the credential in a header. It reports only what the status says: a response
// body (which may echo a key) is never read.
func (v Verifier) ask(ctx context.Context, target string, header map[string]string, who string) (ok bool, msg string) {
	u, err := url.Parse(target)
	if err != nil {
		return false, "Could not check " + who + "."
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false, "Could not check " + who + "."
	}
	for k, val := range header {
		req.Header.Set(k, val)
	}
	req.Header.Set("User-Agent", "turbo-12f-connection-test")
	resp, err := v.client().Do(req)
	if err != nil {
		return false, "Could not reach " + who + ". Try again in a moment."
	}
	_ = resp.Body.Close()
	switch {
	case resp.StatusCode/100 == 2:
		return true, who + " accepted it."
	case resp.StatusCode == http.StatusTooManyRequests:
		return true, who + " accepted it (it is rate limiting you right now)."
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusBadRequest:
		return false, who + " refused it. Replace it with a working one."
	}
	return false, fmt.Sprintf("%s answered HTTP %d.", who, resp.StatusCode)
}

// Test checks what the person's connection of a kind holds, one result per thing. Nothing is run and nothing is
// billed: an API key is asked for the model list, GitHub for the signed-in user.
func (s Store) Test(ctx context.Context, email, kind string, app GitHubApp, v Verifier) ([]TestResult, error) {
	email = normalize(email)
	if !validKind(kind) {
		return nil, fmt.Errorf("%w: unknown connection %q", ErrBadInput, kind)
	}
	r, ok, err := s.read(email, kind)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &NotConnectedError{Kind: kind}
	}
	c, err := s.open(email, kind, r)
	if err != nil {
		return nil, err
	}
	var out []TestResult
	add := func(field string, ok, verified bool, msg string) {
		out = append(out, TestResult{Field: field, Title: FieldTitle(field), OK: ok, Verified: verified, Message: msg})
	}
	for _, f := range Fields[kind] {
		val := c[f]
		if val == "" {
			continue
		}
		switch f {
		case FieldAccessToken:
			tok, err := s.GitHubToken(ctx, email, app)
			if err != nil {
				add(f, false, true, "Your GitHub sign-in expired: sign in with GitHub again.")
				continue
			}
			okk, msg := v.ask(ctx, base(v.GitHubURL, "https://api.github.com")+"/user", map[string]string{"Authorization": "Bearer " + tok, "Accept": "application/vnd.github+json"}, "GitHub")
			add(f, okk, true, msg)
		case FieldAnthropicKey:
			okk, msg := v.ask(ctx, base(v.AnthropicURL, "https://api.anthropic.com")+"/v1/models?limit=1", map[string]string{"x-api-key": val, "anthropic-version": "2023-06-01"}, "Anthropic")
			add(f, okk, true, msg)
		case FieldOpenAIKey:
			okk, msg := v.ask(ctx, base(v.OpenAIURL, "https://api.openai.com")+"/v1/models", map[string]string{"Authorization": "Bearer " + val}, "OpenAI")
			add(f, okk, true, msg)
		case FieldGeminiKey:
			okk, msg := v.ask(ctx, base(v.GeminiURL, "https://generativelanguage.googleapis.com")+"/v1beta/models?pageSize=1", map[string]string{"x-goog-api-key": val}, "Google")
			add(f, okk, true, msg)
		case FieldCloudflareToken:
			okk, msg := v.ask(ctx, base(v.CloudflareURL, "https://api.cloudflare.com/client/v4")+"/accounts/"+url.PathEscape(c[FieldCloudflareAccount]),
				map[string]string{"Authorization": "Bearer " + val}, "Cloudflare")
			if okk {
				msg = "Cloudflare accepted the token for this account."
			} else if strings.HasSuffix(msg, "refused it. Replace it with a working one.") {
				msg = "Cloudflare refused the token for this account. Check the account id, and that the token has Account read, Workers Scripts Edit and D1 Edit."
			}
			add(f, okk, true, msg)
		case FieldVercelToken:
			path := "/v2/user"
			if team := c[FieldVercelTeam]; team != "" {
				if strings.HasPrefix(team, "team_") {
					path = "/v2/teams/" + url.PathEscape(team)
				} else {
					path = "/v2/teams?slug=" + url.QueryEscape(team)
				}
			}
			okk, msg := v.ask(ctx, base(v.VercelURL, "https://api.vercel.com")+path, map[string]string{"Authorization": "Bearer " + val}, "Vercel")
			add(f, okk, true, msg)
		case FieldAuthJSON:
			var obj map[string]any
			if json.Unmarshal([]byte(val), &obj) != nil || len(obj) == 0 {
				add(f, false, false, "This is not a sign-in file: it should be a JSON object. Replace it.")
				continue
			}
			add(f, true, false, "The file looks complete. The provider has no way to check a sign-in file, so only a run proves it works.")
		case FieldGCPProject:
			if err := ValidGCPProject(val); err != nil {
				add(f, false, false, "This is not a Google Cloud project ID. Replace it.")
				continue
			}
			loc := GCPLocation(c[FieldGCPLocation])
			if err := ValidGCPLocation(loc); err != nil {
				add(f, false, false, "This is not a Google Cloud location (such as global, us or europe-west4). Replace it.")
				continue
			}
			add(f, true, false, "Runs use the Gemini Enterprise licence of project "+val+" ("+loc+"), not your personal account. The ID looks right, but only a run proves your Google account holds a licence on that project.")
		case FieldOAuthToken:
			if len(fileBytes(val)) == 0 {
				add(f, false, false, "The file is empty. Replace it.")
				continue
			}
			add(f, true, false, "The file looks complete. The provider has no way to check a sign-in file, so only a run proves it works.")
		}
	}
	return out, nil
}
