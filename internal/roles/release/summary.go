package release

import (
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func RenderPRBody(h record.Home, req string, g GateResult, checks *Checks, plain, detailed string) (string, error) {
	var parts []string
	var briefText string
	if h.Dir != "" && req != "" {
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
	return strings.Join(parts, "\n---\n\n") + "\n", nil
}
