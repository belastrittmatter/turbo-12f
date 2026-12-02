package trysite

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/hosting"
)

// Request is one project's wish to publish its latest build.
type Request struct {
	Project   string
	Tree      string
	RequestID string
	By        string
	// Info is what the project's configuration says at the commit being published (hosting.Inspect).
	Info hosting.Project
}

// Build produces the project's built output (its dist/). It runs only after a slot is reserved, because building
// takes minutes and costs a job's time.
type Build func(ctx context.Context) (dist string, err error)

// Outcome is how a publish ended.
type Outcome struct {
	// State is Live or Refused. A publish that failed returns an error instead.
	State string
	URL   string
	// Reason is why a refused publish was turned away.
	Reason    string
	Provider  string
	ExpiresAt time.Time
	Notes     []string
	// Swept is how many expired sites the publish deleted first.
	Swept int
}

// NeedsOwnAccount is what a project that needs its Worker is told when the factory can only serve static files.
func NeedsOwnAccount(why string) string {
	if why == "" {
		return "This project needs its own account: it has a server part, and the factory's free test site serves static pages only. Connect your own Cloudflare account under Your connections to put it online."
	}
	return "This project needs its own account: " + why + ", and the factory's free test site serves static pages only. Connect your own Cloudflare account under Your connections to put it online."
}

// NotSetUp is what a publish says when the factory has no test-site account.
const NotSetUp = "Free test sites are not set up on this factory yet. Connect your own Cloudflare or Vercel account under Your connections to put the project online."

var nonLabel = regexp.MustCompile(`[^a-z0-9]+`)

// SiteName is the site's name at the provider: try-<project>.
func SiteName(project string) string {
	n := "try-" + strings.Trim(nonLabel.ReplaceAllString(strings.ToLower(project), "-"), "-")
	if len(n) > 52 {
		n = strings.TrimRight(n[:52], "-")
	}
	return n
}

// Host is the address of the project's site under the test domain, "" without one.
func (c Config) Host(project string) string {
	if c.Domain == "" {
		return ""
	}
	label := strings.Trim(nonLabel.ReplaceAllString(strings.ToLower(project), "-"), "-")
	if len(label) > 63 {
		label = strings.TrimRight(label[:63], "-")
	}
	if label == "" {
		return ""
	}
	return label + "." + c.Domain
}

// databasesOf names the test copy of each D1 database of the project, by binding.
func databasesOf(name string, info hosting.Project) map[string]string {
	if info.Config == nil {
		return nil
	}
	binds := info.Config.D1()
	if len(binds) == 0 {
		return nil
	}
	out := map[string]string{}
	for i, b := range binds {
		n := name
		if i > 0 {
			n = name + "-" + strings.Trim(nonLabel.ReplaceAllString(strings.ToLower(b.Binding), "-"), "-")
		}
		out[b.Binding] = n
	}
	return out
}

// Publish puts the project's build online for cfg.TTL. In order: every expired site is swept; the provider that
// can serve the project is chosen (a project needing its Worker cannot use Vercel); a slot is reserved if the limits
// allow, else the attempt is recorded as refused with the reason and the time it frees up; the project is built and
// uploaded; the site is recorded live with its expiry.
func (s Store) Publish(ctx context.Context, cfg Config, providers []Provider, req Request, build Build) (Outcome, error) {
	var out Outcome
	sweep, err := s.Sweep(ctx, providers)
	out.Swept = sweep.Deleted
	for _, e := range sweep.Failed {
		out.Notes = append(out.Notes, "could not delete an expired test site yet: "+e.Error())
	}
	if err != nil {
		return out, err
	}
	if err := s.prune(ctx); err != nil {
		return out, err
	}
	refuse := func(provider, reason string) (Outcome, error) {
		out.State, out.Reason = Refused, reason
		return out, s.recordRefusal(ctx, req.Project, provider, req.RequestID, req.By, reason)
	}

	var prov Provider
	for _, p := range providers {
		if req.Info.NeedsServer && !p.ServesServer() {
			continue
		}
		prov = p
		break
	}
	switch {
	case len(providers) == 0:
		return refuse("", NotSetUp)
	case prov == nil:
		return refuse("", NeedsOwnAccount(req.Info.Why))
	}
	out.Provider = prov.Name()

	name := SiteName(req.Project)
	dbs := databasesOf(name, req.Info)
	dbNames := slices.Sorted(maps.Values(dbs))
	if refusal, err := s.Check(ctx, req.Project, cfg.Limits); err != nil {
		return out, err
	} else if refusal != nil {
		return refuse(prov.Name(), refusal.Reason)
	}
	id, err := s.reserve(ctx, attempt{project: req.Project, provider: prov.Name(), tree: req.Tree, resource: name,
		requestID: req.RequestID, by: req.By, databases: dbNames}, cfg.Limits)
	if err != nil {
		return out, err
	}
	if id == 0 {
		// Another publish took the last slot between the check and the reservation.
		refusal, err := s.Check(ctx, req.Project, cfg.Limits)
		if err != nil {
			return out, err
		}
		if refusal == nil {
			refusal = &Refusal{Reason: "The factory's free test sites are all in use; try again in a few minutes."}
		}
		return refuse(prov.Name(), refusal.Reason)
	}

	dist, err := build(ctx)
	if err != nil {
		_ = s.markFailed(ctx, id, "The build failed: "+err.Error(), false)
		return out, fmt.Errorf("building the test site: %w", err)
	}
	pub, err := prov.Publish(ctx, Site{Name: name, Dist: dist, Project: req.Info, Domain: cfg.Host(req.Project), Databases: dbs})
	if err != nil {
		_ = s.markFailed(ctx, id, "The upload to "+prov.Name()+" failed: "+err.Error(), true)
		return out, fmt.Errorf("publishing the test site on %s: %w", prov.Name(), err)
	}
	expires, err := s.markLive(ctx, id, pub.URL, cfg.TTL)
	if err != nil {
		return out, err
	}
	out.State, out.URL, out.ExpiresAt = Live, pub.URL, expires
	if pub.Note != "" {
		out.Notes = append(out.Notes, pub.Note)
	}
	return out, nil
}
