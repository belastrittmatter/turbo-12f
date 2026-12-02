package hosting

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Health checks that a freshly deployed site answers. A new address can take a minute to resolve, so it asks a few
// times before it gives up.
type Health struct {
	HTTP  *http.Client
	Tries int
	Every time.Duration
	Sleep func(time.Duration)
}

// Check asks for the site's front page until it answers with a success or a redirect. A Vercel site that asks
// visitors to sign in (401 or 403 from Vercel itself) is up: that is its owner's choice, not an outage.
func (h Health) Check(ctx context.Context, siteURL string) error {
	tries, every, sleep := h.Tries, h.Every, h.Sleep
	if tries <= 0 {
		tries = 12
	}
	if every <= 0 {
		every = 5 * time.Second
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	client := h.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	var last error
	for i := range tries {
		if i > 0 {
			sleep(every)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, siteURL, nil)
		if err != nil {
			return err
		}
		req.Header.Set("User-Agent", "turbo-12f-health")
		resp, err := client.Do(req)
		if err != nil {
			last = fmt.Errorf("GET %s: %v", siteURL, scrubURLError(err))
			continue
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode < 400:
			return nil
		case (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) && resp.Header.Get("X-Vercel-Id") != "":
			return nil
		}
		last = fmt.Errorf("GET %s: HTTP %d", siteURL, resp.StatusCode)
	}
	return last
}
