// Package integrations describes the third-party services a project connects to: what each is used for, how it
// authenticates, and the environment variables the project's code reads. A spec records them; the project's
// environment settings, the deploy and the Engineer's skill all read this one description.
package integrations

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/envname"
)

type Auth string

const (
	OAuthApp      Auth = "oauth_app"
	APIKey        Auth = "api_key"
	WebhookSecret Auth = "webhook_secret"
)

var Auths = []Auth{OAuthApp, APIKey, WebhookSecret}

const Tag = "integrations"

type Integration struct {
	Provider     string   `json:"provider"`
	Name         string   `json:"name,omitempty"`
	Use          string   `json:"use"`
	Auth         Auth     `json:"auth"`
	EnvVars      []string `json:"env_vars"`
	CallbackPath string   `json:"callback_path,omitempty"`
}

type Provider struct {
	ID       string
	Name     string
	KeysURL  string
	KeysHint string
}

var known = []Provider{
	{"google", "Google", "https://console.cloud.google.com/apis/credentials", "Google Cloud console, APIs and Services, Credentials: create an OAuth client ID and copy its client ID and secret."},
	{"github", "GitHub", "https://github.com/settings/developers", "GitHub, Settings, Developer settings: create an OAuth app or GitHub App and copy its client ID and secret."},
	{"linkedin", "LinkedIn", "https://www.linkedin.com/developers/apps", "LinkedIn developer portal: create an app, add Sign In with LinkedIn using OpenID Connect, and copy its client ID and secret."},
	{"slack", "Slack", "https://api.slack.com/apps", "Slack API, Your Apps: create an app and copy its bot token and signing secret."},
	{"stripe", "Stripe", "https://dashboard.stripe.com/test/apikeys", "Stripe dashboard, Developers, API keys for the secret key; Webhooks for the signing secret. Start with test keys."},
	{"rest-api", "REST API", "", "The service's own API settings page: create an API key or token and copy it."},
}

func Known() []Provider { return slices.Clone(known) }

func Lookup(id string) (Provider, bool) {
	for _, p := range known {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (i Integration) Label() string {
	if n := strings.TrimSpace(i.Name); n != "" {
		return n
	}
	if p, ok := Lookup(i.Provider); ok {
		return p.Name
	}
	return i.Provider
}

func (i Integration) Path() string {
	if i.CallbackPath != "" {
		return i.CallbackPath
	}
	switch i.Auth {
	case OAuthApp:
		return "/api/auth/" + i.Provider + "/callback"
	case WebhookSecret:
		return "/api/webhooks/" + i.Provider
	}
	return ""
}

func (i Integration) KeysURL() string {
	p, _ := Lookup(i.Provider)
	return p.KeysURL
}

func (i Integration) KeysHint() string {
	if p, ok := Lookup(i.Provider); ok {
		return p.KeysHint
	}
	return "The service's own settings page: create a key or app and copy its values."
}

var (
	providerRe = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	envNameRe  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,63}$`)
	pathRe     = regexp.MustCompile(`^/[A-Za-z0-9._~/-]*$`)
)

const MaxIntegrations = 12

func Check(list []Integration) []string {
	var out []string
	if len(list) > MaxIntegrations {
		out = append(out, fmt.Sprintf("integrations: at most %d", MaxIntegrations))
	}
	seenProvider := map[string]bool{}
	seenVar := map[string]string{}
	for n, in := range list {
		where := fmt.Sprintf("integrations[%d]", n)
		if !providerRe.MatchString(in.Provider) || len(in.Provider) > 32 {
			out = append(out, fmt.Sprintf("%s.provider: %q must be lower-case words joined by dashes (google, github, linkedin, slack, stripe, rest-api or the service's own name)", where, in.Provider))
		} else {
			where = "integration " + in.Provider
			if seenProvider[in.Provider] {
				out = append(out, fmt.Sprintf("%s: listed twice; one integration per provider, list every env var in it", where))
			}
			seenProvider[in.Provider] = true
		}
		if strings.TrimSpace(in.Use) == "" {
			out = append(out, where+".use: say in one line what the project uses it for")
		}
		if !slices.Contains(Auths, in.Auth) {
			out = append(out, fmt.Sprintf("%s.auth: %q must be oauth_app, api_key or webhook_secret", where, in.Auth))
		}
		if len(in.EnvVars) == 0 {
			out = append(out, where+".env_vars: name the environment variables the code reads (upper-case, such as GOOGLE_CLIENT_ID)")
		}
		for _, v := range in.EnvVars {
			switch {
			case !envNameRe.MatchString(v):
				out = append(out, fmt.Sprintf("%s.env_vars: %q must be upper-case letters, digits and underscores", where, v))
			case envname.Valid(v) != nil:
				out = append(out, fmt.Sprintf("%s.env_vars: %v", where, envname.Valid(v)))
			case seenVar[v] != "" && seenVar[v] != in.Provider:
				out = append(out, fmt.Sprintf("%s.env_vars: %s is already used by %s", where, v, seenVar[v]))
			}
			seenVar[v] = in.Provider
		}
		if in.CallbackPath != "" && (in.Auth == APIKey || !pathRe.MatchString(in.CallbackPath) || strings.Contains(in.CallbackPath, "..")) {
			out = append(out, fmt.Sprintf("%s.callback_path: %q must be a path such as /api/auth/google/callback, and only for oauth_app or webhook_secret", where, in.CallbackPath))
		}
	}
	return out
}

func Vars(list []Integration) []string {
	var out []string
	for _, in := range list {
		for _, v := range in.EnvVars {
			if !slices.Contains(out, v) {
				out = append(out, v)
			}
		}
	}
	return out
}

func AuthNames() []string {
	out := make([]string, len(Auths))
	for i, a := range Auths {
		out[i] = string(a)
	}
	return out
}
