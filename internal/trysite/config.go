// Package trysite is the factory's free test site: any project can publish a short-lived copy of its latest build on
// the factory's own hosting account, to show it to someone. It is limited so it stays free: a site lives for two hours,
// at most three are live across the whole factory, and a project publishes at most three a day (all configurable).
//
// Nothing here runs on a timer. A site is "expired" for everyone once its two hours pass (the page stops linking it);
// the provider's copy is deleted by the next publish, which sweeps every expired site first, and by a cheap sweep step
// of any worker job that runs anyway. No job ever sleeps to wait for an expiry.
package trysite

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// The environment variables of the factory's test-site account and limits.
const (
	DomainEnv            = "T12_TRY_DOMAIN"
	VercelTokenEnv       = "T12_TRY_VERCEL_TOKEN"
	VercelTeamEnv        = "T12_TRY_VERCEL_TEAM"
	CloudflareTokenEnv   = "T12_TRY_CLOUDFLARE_TOKEN"
	CloudflareAccountEnv = "T12_TRY_CLOUDFLARE_ACCOUNT"
	TTLEnv               = "T12_TRY_TTL"
	MaxLiveEnv           = "T12_TRY_MAX_LIVE"
	PerProjectDayEnv     = "T12_TRY_PER_PROJECT_DAY"
)

// Defaults of the limits.
const (
	DefaultTTL           = 2 * time.Hour
	DefaultMaxLive       = 3
	DefaultPerProjectDay = 3
)

// Window is the period the per-project daily limit counts over.
const Window = 24 * time.Hour

// Limits are what keeps the test site free. The server reads only these (it holds no provider token).
type Limits struct {
	TTL           time.Duration
	MaxLive       int
	PerProjectDay int
}

// Config is the factory's test-site account and limits, read from the environment of the worker.
type Config struct {
	Limits
	// Domain is the base domain sites are served under (<project>.<Domain>); "" uses the provider's own address.
	Domain string

	VercelToken, VercelTeam            string
	CloudflareToken, CloudflareAccount string
}

// LimitsFromEnv reads the limits; a missing value is its default and a malformed one is an error.
func LimitsFromEnv(getenv func(string) string) (Limits, error) {
	l := Limits{TTL: DefaultTTL, MaxLive: DefaultMaxLive, PerProjectDay: DefaultPerProjectDay}
	if v := strings.TrimSpace(getenv(TTLEnv)); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d < time.Minute {
			return l, fmt.Errorf("%s is %q: use a duration of at least a minute, such as 2h", TTLEnv, v)
		}
		l.TTL = d
	}
	for env, dst := range map[string]*int{MaxLiveEnv: &l.MaxLive, PerProjectDayEnv: &l.PerProjectDay} {
		if v := strings.TrimSpace(getenv(env)); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return l, fmt.Errorf("%s is %q: use a whole number of at least 1", env, v)
			}
			*dst = n
		}
	}
	return l, nil
}

// ConfigFromEnv reads the account and the limits. The tokens are registered with the runner, so no command output
// records them.
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	l, err := LimitsFromEnv(getenv)
	if err != nil {
		return Config{}, err
	}
	c := Config{
		Limits:            l,
		Domain:            strings.Trim(strings.TrimSpace(getenv(DomainEnv)), "."),
		VercelToken:       strings.TrimSpace(getenv(VercelTokenEnv)),
		VercelTeam:        strings.TrimSpace(getenv(VercelTeamEnv)),
		CloudflareToken:   strings.TrimSpace(getenv(CloudflareTokenEnv)),
		CloudflareAccount: strings.TrimSpace(getenv(CloudflareAccountEnv)),
	}
	runner.RegisterSecret(c.VercelToken)
	runner.RegisterSecret(c.CloudflareToken)
	return c, nil
}

// Configured says whether the factory has any account to publish on.
func (c Config) Configured() bool {
	return c.CloudflareToken != "" && c.CloudflareAccount != "" || c.VercelToken != ""
}
