package trysite

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	adapterhosting "github.com/huyle-gradion/turbo-12f/internal/adapters/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/hosting"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

type fakeProvider struct {
	name   string
	server bool
	mu     sync.Mutex
	pub    []string
	del    []string
	failOn string
}

func (f *fakeProvider) Name() string       { return f.name }
func (f *fakeProvider) ServesServer() bool { return f.server }
func (f *fakeProvider) Publish(_ context.Context, s Site) (Published, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failOn == s.Name {
		return Published{}, errors.New("provider said no")
	}
	f.pub = append(f.pub, s.Name)
	return Published{URL: "https://" + s.Name + ".test"}, nil
}
func (f *fakeProvider) Delete(_ context.Context, resource string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.del = append(f.del, resource)
	return nil
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(t *testing.T) (Store, *fakeClock) {
	t.Helper()
	home := recordtest.New(t)
	clk := &fakeClock{t: time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)}
	s := Open(home.DB)
	s.Now = clk.now
	return s, clk
}

func okBuild(context.Context) (string, error) { return "/dist", nil }

func publish(t *testing.T, s Store, p Provider, project string, info hosting.Project) Outcome {
	t.Helper()
	out, err := s.Publish(context.Background(), Config{Limits: Limits{TTL: 2 * time.Hour, MaxLive: 3, PerProjectDay: 3}},
		[]Provider{p}, Request{Project: project, Info: info}, okBuild)
	if err != nil {
		t.Fatalf("publish %s: %v", project, err)
	}
	return out
}

func TestAProjectPublishesAndIsLiveForTwoHoursThenExpired(t *testing.T) {
	s, clk := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	out := publish(t, s, p, "sproutdo", hosting.Project{})
	if out.State != Live || out.URL != "https://try-sproutdo.test" || !out.ExpiresAt.Equal(clk.now().Add(2*time.Hour)) {
		t.Fatalf("outcome = %+v", out)
	}
	st, err := s.StatusOf(context.Background(), "sproutdo")
	if err != nil || st.State != Live || st.URL == "" || st.RemainingSeconds != 7200 {
		t.Fatalf("status = %+v, %v", st, err)
	}
	clk.add(2*time.Hour + time.Second)
	st, _ = s.StatusOf(context.Background(), "sproutdo")
	if st.State != "expired" || st.URL != "" {
		t.Fatalf("an expired site must not be linked: %+v", st)
	}
	if none, _ := s.StatusOf(context.Background(), "never-published"); none.State != "none" {
		t.Fatalf("status = %+v", none)
	}
}

func TestPublishRefusesAtThreeLiveAndSaysWhenOneFreesUp(t *testing.T) {
	s, clk := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	publish(t, s, p, "a", hosting.Project{})
	clk.add(10 * time.Minute)
	publish(t, s, p, "b", hosting.Project{})
	clk.add(10 * time.Minute)
	publish(t, s, p, "c", hosting.Project{})
	clk.add(10 * time.Minute)
	out := publish(t, s, p, "d", hosting.Project{})
	if out.State != Refused {
		t.Fatalf("a fourth live site must be refused: %+v", out)
	}
	for _, want := range []string{"3 sites", "12:00 UTC", "in 1 h 30 min"} {
		if !strings.Contains(out.Reason, want) {
			t.Errorf("reason %q lacks %q", out.Reason, want)
		}
	}
	if len(p.pub) != 3 {
		t.Fatalf("a refused publish must upload nothing: %v", p.pub)
	}
	st, _ := s.StatusOf(context.Background(), "d")
	if st.State != Refused || st.Reason != out.Reason {
		t.Fatalf("the page must show the refusal: %+v", st)
	}
	if out := publish(t, s, p, "a", hosting.Project{}); out.State != Live {
		t.Fatalf("republishing a live project is allowed: %+v", out)
	}
	clk.add(2 * time.Hour)
	if out := publish(t, s, p, "d", hosting.Project{}); out.State != Live {
		t.Fatalf("d should publish after the others expired: %+v", out)
	}
}

func TestPublishRefusesAtThreePerProjectPerDayAndSaysWhenItFrees(t *testing.T) {
	s, clk := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	for i := range 3 {
		if out := publish(t, s, p, "busy", hosting.Project{}); out.State != Live {
			t.Fatalf("publish %d: %+v", i, out)
		}
		clk.add(3 * time.Hour)
	}
	out := publish(t, s, p, "busy", hosting.Project{})
	if out.State != Refused || !strings.Contains(out.Reason, "3 test sites in the last 24 hours") || !strings.Contains(out.Reason, "10:00 UTC") {
		t.Fatalf("outcome = %+v", out)
	}
	if out := publish(t, s, p, "other", hosting.Project{}); out.State != Live {
		t.Fatalf("the limit is per project: %+v", out)
	}
	clk.add(15*time.Hour + time.Minute)
	if out := publish(t, s, p, "busy", hosting.Project{}); out.State != Live {
		t.Fatalf("the day passed: %+v", out)
	}
}

func TestExpiredSitesAreDeletedByTheNextPublishAndLiveOnesAreKept(t *testing.T) {
	s, clk := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	publish(t, s, p, "old", hosting.Project{})
	clk.add(time.Hour)
	publish(t, s, p, "young", hosting.Project{})
	clk.add(time.Hour + time.Minute)
	out := publish(t, s, p, "third", hosting.Project{})
	if out.Swept != 1 || len(p.del) != 1 || p.del[0] != "try-old" {
		t.Fatalf("swept %d, deleted %v: only the expired site goes", out.Swept, p.del)
	}
	if rep, err := s.Sweep(context.Background(), []Provider{p}); err != nil || rep.Deleted != 0 {
		t.Fatalf("a site is deleted once: %+v %v", rep, err)
	}
	clk.add(3 * time.Hour)
	rep, err := s.Sweep(context.Background(), []Provider{p})
	if err != nil || rep.Deleted != 2 {
		t.Fatalf("sweep = %+v, %v", rep, err)
	}
}

func TestRepublishingDoesNotDeleteTheNewSiteWhenTheOldRowExpires(t *testing.T) {
	s, clk := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	publish(t, s, p, "same", hosting.Project{})
	clk.add(time.Hour)
	publish(t, s, p, "same", hosting.Project{})
	clk.add(time.Hour + time.Minute)
	if rep, err := s.Sweep(context.Background(), []Provider{p}); err != nil || rep.Deleted != 0 || len(p.del) != 0 {
		t.Fatalf("both rows share one site; it must stay while the newer is live: %+v %v %v", rep, err, p.del)
	}
	clk.add(time.Hour)
	if rep, _ := s.Sweep(context.Background(), []Provider{p}); rep.Deleted != 1 || len(p.del) != 1 {
		t.Fatalf("deleted %v", p.del)
	}
}

func TestAProjectThatNeedsItsServerIsToldToUseItsOwnAccountOnVercel(t *testing.T) {
	s, _ := setup(t)
	vercel := &fakeProvider{name: "vercel", server: false}
	info := hosting.Project{NeedsServer: true, Why: "it uses a D1 database"}
	out := publish(t, s, vercel, "withdb", info)
	if out.State != Refused || !strings.Contains(out.Reason, "needs its own account") || !strings.Contains(out.Reason, "D1 database") {
		t.Fatalf("outcome = %+v", out)
	}
	if len(vercel.pub) != 0 {
		t.Fatal("nothing may be uploaded to Vercel for an app that needs a server")
	}
	if static := publish(t, s, vercel, "static", hosting.Project{}); static.State != Live {
		t.Fatalf("a static app publishes on Vercel: %+v", static)
	}
	cf := &fakeProvider{name: "cloudflare", server: true}
	out, err := s.Publish(context.Background(), Config{Limits: Limits{TTL: time.Hour, MaxLive: 3, PerProjectDay: 3}},
		[]Provider{vercel, cf}, Request{Project: "withdb", Info: info}, okBuild)
	if err != nil || out.State != Live || out.Provider != "cloudflare" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
}

func TestPublishSaysSoWhenTheFactoryHasNoAccount(t *testing.T) {
	s, _ := setup(t)
	out, err := s.Publish(context.Background(), Config{Limits: Limits{TTL: time.Hour, MaxLive: 3, PerProjectDay: 3}}, nil,
		Request{Project: "x"}, okBuild)
	if err != nil || out.State != Refused || out.Reason != NotSetUp {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
}

func TestFailedBuildAndFailedUploadAreRecordedAndNeverBlockTheSlot(t *testing.T) {
	s, _ := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true, failOn: "try-bad"}
	cfg := Config{Limits: Limits{TTL: time.Hour, MaxLive: 1, PerProjectDay: 3}}
	_, err := s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: "nobuild"},
		func(context.Context) (string, error) { return "", errors.New("vite exploded") })
	if err == nil || !strings.Contains(err.Error(), "vite exploded") {
		t.Fatalf("err = %v", err)
	}
	st, _ := s.StatusOf(context.Background(), "nobuild")
	if st.State != Failed || !strings.Contains(st.Reason, "vite exploded") {
		t.Fatalf("status = %+v", st)
	}
	if _, err := s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: "bad"}, okBuild); err == nil {
		t.Fatal("expected the upload to fail")
	}
	if out, err := s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: "good"}, okBuild); err != nil || out.State != Live {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
	if len(p.del) != 1 || p.del[0] != "try-bad" {
		t.Fatalf("deleted %v", p.del)
	}
	if rep, err := s.Sweep(context.Background(), []Provider{p}); err != nil || rep.Deleted != 0 {
		t.Fatalf("sweep = %+v %v", rep, err)
	}
}

func TestParallelPublishesNeverExceedTheLiveLimit(t *testing.T) {
	s, _ := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	cfg := Config{Limits: Limits{TTL: time.Hour, MaxLive: 3, PerProjectDay: 3}}
	var wg sync.WaitGroup
	outs := make([]Outcome, 6)
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out, err := s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: fmt.Sprintf("p%d", i)}, okBuild)
			if err != nil {
				t.Error(err)
			}
			outs[i] = out
		}()
	}
	wg.Wait()
	live := 0
	for _, o := range outs {
		if o.State == Live {
			live++
		}
	}
	if live != 3 {
		t.Fatalf("%d sites went live with a limit of 3: %v", live, outs)
	}
}

func TestCheckIsWhatTheServerAsksBeforeSpendingAWorkerRun(t *testing.T) {
	s, _ := setup(t)
	p := &fakeProvider{name: "cloudflare", server: true}
	l := Limits{TTL: time.Hour, MaxLive: 2, PerProjectDay: 3}
	if r, err := s.Check(context.Background(), "x", l); err != nil || r != nil {
		t.Fatalf("empty factory: %v %v", r, err)
	}
	cfg := Config{Limits: l}
	for _, name := range []string{"a", "b"} {
		if _, err := s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: name}, okBuild); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Check(context.Background(), "x", l)
	if err != nil || r == nil || r.FreesAt.IsZero() {
		t.Fatalf("refusal = %+v, %v", r, err)
	}
	if r, _ := s.Check(context.Background(), "a", l); r != nil {
		t.Fatalf("a live project may publish again: %+v", r)
	}
}

func TestLimitsFromEnvHaveTheDefaultsAndRejectNonsense(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	l, err := LimitsFromEnv(env(nil))
	if err != nil || l.TTL != 2*time.Hour || l.MaxLive != 3 || l.PerProjectDay != 3 {
		t.Fatalf("defaults = %+v, %v", l, err)
	}
	l, err = LimitsFromEnv(env(map[string]string{TTLEnv: "30m", MaxLiveEnv: "5", PerProjectDayEnv: "1"}))
	if err != nil || l.TTL != 30*time.Minute || l.MaxLive != 5 || l.PerProjectDay != 1 {
		t.Fatalf("configured = %+v, %v", l, err)
	}
	for _, bad := range []map[string]string{{TTLEnv: "soon"}, {MaxLiveEnv: "0"}, {PerProjectDayEnv: "-1"}, {TTLEnv: "5s"}} {
		if _, err := LimitsFromEnv(env(bad)); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestHostAndSiteNameAreDNSLabels(t *testing.T) {
	c := Config{Domain: "try.turbo-12f.ggff.net"}
	if got := c.Host("Cone Labs/Sprout_Do"); got != "cone-labs-sprout-do.try.turbo-12f.ggff.net" {
		t.Fatalf("host = %q", got)
	}
	if (Config{}).Host("x") != "" {
		t.Fatal("no domain, no host")
	}
	if got := SiteName(strings.Repeat("a", 80)); len(got) > 52 || !strings.HasPrefix(got, "try-") {
		t.Fatalf("name = %q", got)
	}
}

func TestVercelSiteIsPublishedToTheTeamAndDeletedAfterItExpires(t *testing.T) {
	type req struct{ method, path, query, auth string }
	var mu sync.Mutex
	var calls []req
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		calls = append(calls, req{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization")})
		mu.Unlock()
		if r.Method == http.MethodPost && r.URL.Path == "/v13/deployments" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "d1", "url": "try-sproutdo-abc.vercel.app", "readyState": "READY", "alias": []string{"try-sproutdo.vercel.app"}})
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	dist := t.TempDir()
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte("<h1>x</h1>"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, clk := setup(t)
	vp := vercelProvider{adapterhosting.Direct{VercelURL: srv.URL}, hosting.VercelAccount{Token: "tok-try", Team: "cone-labs"}}
	cfg := Config{Limits: Limits{TTL: 2 * time.Hour, MaxLive: 3, PerProjectDay: 3}}
	out, err := s.Publish(context.Background(), cfg, []Provider{vp}, Request{Project: "sproutdo"},
		func(context.Context) (string, error) { return dist, nil })
	if err != nil || out.State != Live || out.URL != "https://try-sproutdo.vercel.app" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
	clk.add(2*time.Hour + time.Minute)
	rep, err := s.Sweep(context.Background(), []Provider{vp})
	if err != nil || rep.Deleted != 1 {
		t.Fatalf("sweep = %+v, %v", rep, err)
	}
	mu.Lock()
	defer mu.Unlock()
	var sawDelete bool
	for _, c := range calls {
		if c.auth != "Bearer tok-try" || !strings.Contains(c.query, "slug=cone-labs") {
			t.Errorf("%s %s?%s: auth %q must be the factory's, scoped to the team", c.method, c.path, c.query, c.auth)
		}
		if c.method == http.MethodDelete && c.path == "/v9/projects/try-sproutdo" {
			sawDelete = true
		}
	}
	if !sawDelete {
		t.Fatalf("the project was not deleted at Vercel: %v", calls)
	}
}

type secretProvider struct {
	fakeProvider
	got map[string]string
}

func (p *secretProvider) Publish(ctx context.Context, s Site) (Published, error) {
	p.got = s.Secrets
	return p.fakeProvider.Publish(ctx, s)
}

func TestAMissingIntegrationKeyRefusesTheTestSiteBeforeAnythingIsBuiltAndAKeyIsHandedToTheWorker(t *testing.T) {
	s, _ := setup(t)
	p := &secretProvider{fakeProvider: fakeProvider{name: "cloudflare", server: true}}
	built := false
	build := func(context.Context) (string, error) { built = true; return "/dist", nil }
	cfg := Config{Limits: Limits{TTL: 2 * time.Hour, MaxLive: 3, PerProjectDay: 3}}
	advice := "Add your Google key (GOOGLE_CLIENT_ID, GOOGLE_CLIENT_SECRET) in the project's Environment settings for Preview."

	out, err := s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: "sproutdo", Needs: advice}, build)
	if err != nil || out.State != Refused || out.Reason != advice || built || len(p.pub) != 0 {
		t.Fatalf("outcome %+v, built %v, published %v, %v", out, built, p.pub, err)
	}
	if st, _ := s.StatusOf(context.Background(), "sproutdo"); st.State != Refused || st.Reason != advice {
		t.Fatalf("the person sees %+v", st)
	}

	out, err = s.Publish(context.Background(), cfg, []Provider{p}, Request{Project: "sproutdo", Secrets: map[string]string{"GOOGLE_CLIENT_ID": "id-value"}}, build)
	if err != nil || out.State != Live || p.got["GOOGLE_CLIENT_ID"] != "id-value" {
		t.Fatalf("outcome %+v, worker secrets %v, %v", out, p.got, err)
	}
}
