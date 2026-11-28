package cli

import (
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/benchreport"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// benchInterval is how often a run sends its new events to FactoryBench.
const benchInterval = 15 * time.Second

// benchFlushLimit is how long the end of a run waits, in all, for its last FactoryBench events.
const benchFlushLimit = 10 * time.Second

// reportToBench reports the events of req after seq from to FactoryBench while the command goes on, when
// FACTORYBENCH_URL and FACTORYBENCH_TOKEN are set and the request has a source issue; the returned stop sends what is
// left and waits for it until the deadline it is given. Nothing here fails the command. With out, a request that is
// reported prints its attempt id there once, for the bench to finish the attempt.
func reportToBench(h record.Home, req string, from int, preferences func() product.Preferences, out io.Writer) (stop func(deadline time.Time)) {
	nothing := func(time.Time) {}
	if !benchreport.Enabled(os.Getenv) {
		return nothing
	}
	events, _ := h.Events(req)
	if _, ok := fbreport.WorkItem(benchreport.Source(events)); !ok {
		return nothing
	}
	benchreport.Announce(out, req, events)
	prefs := preferences()
	rm := prefs.Roles.Default
	send := fbreport.NewSender(fbreport.OSExec{})
	quit, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		root := ""
		if exe, err := os.Executable(); err == nil {
			root = filepath.Dir(exe)
		}
		r := &benchreport.Reporter{Home: h, Request: req, Send: send, From: from,
			Version: fbreport.ConfigVersionWithHarness(fbreport.OSExec{}, rm.Harness, []string{rm.Harness}, root, benchreport.Settings(prefs, os.Getenv)...)}
		tick := time.NewTicker(benchInterval)
		defer tick.Stop()
		for {
			r.Report()
			select {
			case <-tick.C:
			case <-quit:
				r.Report()
				return
			}
		}
	}()
	return func(deadline time.Time) {
		close(quit)
		select {
		case <-done:
			send.Wait(time.Until(deadline))
		case <-time.After(time.Until(deadline)):
		}
	}
}

// reportRunToBench is reportToBench for a whole run of req; its stop waits at most benchFlushLimit.
func reportRunToBench(h record.Home, req string, prefs product.Preferences, out io.Writer) (stop func()) {
	flush := reportToBench(h, req, 0, func() product.Preferences { return prefs }, out)
	return func() { flush(time.Now().Add(benchFlushLimit)) }
}

// benchPreferences is the product's preferences at rev in repo, the host's defaults when unreadable.
func benchPreferences(repo, rev string) product.Preferences {
	pj, err := gitio.Exec.FileAt(repo, rev, product.ProductPath)
	if err != nil {
		return product.DefaultPreferences()
	}
	prefs, err := gitio.Exec.FileAt(repo, rev, product.PreferencesPath)
	if err != nil {
		return product.DefaultPreferences()
	}
	cfg, _ := product.Parse(pj, prefs)
	return cfg.Preferences
}
