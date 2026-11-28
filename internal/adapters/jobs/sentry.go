package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// sentryTimeout is one page's limit; the Python adapter had none and could hang forever.
const sentryTimeout = 60 * time.Second

// sentry lists the unresolved issues of a project (all pages) and reports those with at
// least config.min_events events in the period. The host is sentry.io.
func sentry(args []string, env common.Env) int {
	o, job, err := readArgs("sentry", args)
	if err != nil {
		return env.Exit(err)
	}
	config, isObject := job["config"].(map[string]any)
	if !isObject {
		return env.Exit(common.Die("sentry: job has no config object"))
	}
	if !common.Truthy(config["org"]) {
		return env.Exit(common.Die("sentry: config.org is required"))
	}
	project, present := config["project_id"]
	if !present {
		return env.Exit(common.Die("sentry: config.project_id is required"))
	}
	period := "14d"
	if v, present := config["period"]; present {
		period = common.Text(v)
	}
	url := fmt.Sprintf("https://sentry.io/api/0/organizations/%s/issues/?project=%s&query=is:unresolved&statsPeriod=%s&limit=100",
		common.Text(config["org"]), common.Text(project), period)
	token := env.Getenv("SENTRY_TOKEN")
	if token == "" {
		return env.Exit(common.Die("sentry: SENTRY_TOKEN is required"))
	}

	first := url
	var issues []any
	for url != "" {
		resp := env.Request("GET", url, token, nil, sentryTimeout)
		if resp.Status != 200 {
			if resp.Status == 0 {
				return env.Exit(common.Die("sentry: request failed: %s", resp.Err))
			}
			return env.Exit(common.Die("sentry: HTTP status %d", resp.Status))
		}
		page, isList := resp.Body.([]any)
		if !isList {
			return env.Exit(common.Die("sentry: response is not a list of issues"))
		}
		issues = append(issues, page...)
		next, err := nextURL(resp.Header)
		if err != nil {
			return env.Exit(common.Die("sentry: %v", err))
		}
		if next != "" && !sameOrigin(first, next) {
			return env.Exit(common.Die("sentry: refusing the next page %q: it is not on the host of the first request", next))
		}
		url = next
	}

	findings := []finding{}
	for _, issue := range issues {
		count, err := field(issue, "count")
		if err != nil {
			return env.Exit(common.Die("sentry: issue is malformed: %v", err))
		}
		events, ok := pyInt(count)
		if !ok {
			return env.Exit(common.Die("sentry: issue count %s is not a number", common.Text(count)))
		}
		threshold, err := minEvents(config)
		if err != nil {
			return env.Exit(common.Die("sentry: %v", err))
		}
		if float64(events) < threshold {
			continue
		}
		id, err := field(issue, "id")
		if err != nil {
			return env.Exit(common.Die("sentry: issue is malformed: %v", err))
		}
		permalink, err := field(issue, "permalink")
		if err != nil {
			return env.Exit(common.Die("sentry: issue is malformed: %v", err))
		}
		findings = append(findings, finding{
			Fingerprint: "sentry:" + common.Text(id),
			Title:       getOr(issue, "title", ""),
			Detail:      common.Text(count) + " events",
			URL:         permalink,
		})
	}
	return env.Exit(writeFindings(o.out, findings))
}

// minEvents is config.min_events, which every run that has an issue to judge must carry.
func minEvents(config map[string]any) (float64, error) {
	number, isNumber := config["min_events"].(json.Number)
	if _, present := config["min_events"]; !present {
		return 0, errors.New("config.min_events is required")
	}
	threshold, err := number.Float64()
	if !isNumber || err != nil {
		return 0, errors.New("config.min_events must be a number")
	}
	return threshold, nil
}

// nextURL is the `rel="next"` link of a Link header that still has results, "" at the last page.
func nextURL(header http.Header) (string, error) {
	for part := range strings.SplitSeq(header.Get("Link"), ",") {
		if !strings.Contains(part, `rel="next"`) || !strings.Contains(part, `results="true"`) {
			continue
		}
		start, end := strings.Index(part, "<"), strings.Index(part, ">")
		if start < 0 || end < 0 {
			return "", errors.New("Link header has a next page without a <url>")
		}
		if end < start {
			return "", nil
		}
		return part[start+1 : end], nil
	}
	return "", nil
}

// pyInt is Python's int(v) for the counts Sentry sends: a number (cut towards zero) or the
// digits of one in a string.
func pyInt(v any) (int64, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, true
		}
		return 0, true
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n, err == nil
	case json.Number:
		if n, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
			return n, true
		}
		f, err := strconv.ParseFloat(x.String(), 64)
		return int64(f), err == nil && !math.IsInf(f, 0) && !math.IsNaN(f)
	}
	return 0, false
}

// sameOrigin is true when both URLs have the same scheme and host (port included). The
// bearer token must never go to a host the first request did not name.
func sameOrigin(a, b string) bool {
	ua, errA := neturl.Parse(a)
	ub, errB := neturl.Parse(b)
	return errA == nil && errB == nil && ua.Scheme != "" && ua.Host != "" &&
		strings.EqualFold(ua.Scheme, ub.Scheme) && strings.EqualFold(ua.Host, ub.Host)
}
