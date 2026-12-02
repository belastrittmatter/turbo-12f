package release

import (
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/issuelink"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func ClosingIssues(h record.Home, reqs ...string) ([]int, error) {
	var all []record.Event
	for _, req := range reqs {
		events, err := h.Events(req)
		if err != nil {
			return nil, err
		}
		all = append(all, events...)
	}
	return issuelink.Numbers(all), nil
}

func RenderPRBody(h record.Home, req string, g GateResult, checks *Checks, plain, detailed string, closes []int) (string, error) {
	var parts []string
	var briefText string
	if h.DB != nil && req != "" {
		brief, err := rollup.BriefOf(h, req)
		if err != nil {
			return "", err
		}
		briefText = rollup.RenderReviewBrief(brief)
		parts = append(parts, "## Release summary (Manifesto #14, #15, #17, #19)\n\n"+briefText)
	}
	if gate := strings.TrimSpace(GateText(g, checks)); gate != "" {
		parts = append(parts, gate)
	}
	if p := strings.TrimSpace(plain); p != "" {
		parts = append(parts, p)
	}
	if d := strings.TrimSpace(detailed); d != "" {
		if briefText != "" {
			if stripped := strings.Replace(d, briefText, "", 1); stripped != d {
				d = stripped
			} else {
				d = strings.Replace(d, strings.TrimSpace(briefText), "", 1)
			}
		}
		if d = strings.TrimSpace(d); d != "" {
			parts = append(parts, d)
		}
	}
	if len(closes) > 0 {
		lines := make([]string, len(closes))
		for i, n := range closes {
			lines[i] = fmt.Sprintf("Closes #%d", n)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n---\n\n") + "\n", nil
}
