package trysite

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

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

const (
	DefaultTTL           = 2 * time.Hour
	DefaultMaxLive       = 3
	DefaultPerProjectDay = 3
)

const Window = 24 * time.Hour

type Limits struct {
	TTL           time.Duration
	MaxLive       int
	PerProjectDay int
}

type Config struct {
	Limits
	Domain string

	VercelToken, VercelTeam            string
	CloudflareToken, CloudflareAccount string
}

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

func (c Config) Configured() bool {
	return c.CloudflareToken != "" && c.CloudflareAccount != "" || c.VercelToken != ""
}
