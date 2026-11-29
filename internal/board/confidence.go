package board

import (
	"fmt"
	"math"
)

// Formula is the Confidence rule in words, shown next to the meter so nobody has to trust a number they cannot
// explain.
const Formula = "Confidence is 0 to 5 points from what the factory has actually recorded for the card: " +
	"1 point for the spec (half once a conversation has started, all of it once the spec is confirmed and planned into tasks), " +
	"2 points for acceptance criteria met, 1.5 points for the pull request's status checks passing, and " +
	"0.5 points for a clean review (it shrinks as advisory findings pile up, to nothing at 5). " +
	"The total is rounded to the nearest whole point. A card with no conversation has no evidence, so it scores 0."

// Signals are the real measurements Confidence is derived from.
type Signals struct {
	Conversation     bool
	Confirmed        bool
	Tasks            int
	CriteriaMet      int
	CriteriaTotal    int
	AdvisoryFindings int
	ChecksTotal      int
	ChecksPassed     int
}

// Part is one term of the Confidence sum.
type Part struct {
	Name   string
	Points float64
	Max    float64
	Note   string
}

// Score applies Formula: the Confidence (0..5) and the terms it adds up.
func Score(s Signals) (int, []Part) {
	spec := Part{Name: "Spec", Max: 1, Note: "no conversation has started"}
	switch {
	case s.Conversation && s.Confirmed && s.Tasks > 0:
		spec.Points, spec.Note = 1, fmt.Sprintf("confirmed and planned into %d task%s", s.Tasks, plural(s.Tasks))
	case s.Conversation:
		spec.Points, spec.Note = 0.5, "a conversation is gathering the spec; it is not confirmed and planned yet"
	}
	criteria := Part{Name: "Criteria met", Max: 2, Note: "the plan has no acceptance criteria yet"}
	if s.CriteriaTotal > 0 {
		criteria.Points = 2 * float64(s.CriteriaMet) / float64(s.CriteriaTotal)
		criteria.Note = fmt.Sprintf("%d of %d acceptance criteria met", s.CriteriaMet, s.CriteriaTotal)
	}
	checks := Part{Name: "Status checks", Max: 1.5, Note: "no pull request checks yet"}
	if s.ChecksTotal > 0 {
		checks.Points = 1.5 * float64(s.ChecksPassed) / float64(s.ChecksTotal)
		checks.Note = fmt.Sprintf("%d of %d checks passing", s.ChecksPassed, s.ChecksTotal)
	}
	review := Part{Name: "Review", Max: 0.5, Note: "nothing to review before the spec is planned"}
	if s.Conversation && s.Confirmed && s.Tasks > 0 {
		review.Points = 0.5 * (1 - math.Min(1, float64(s.AdvisoryFindings)/5))
		review.Note = fmt.Sprintf("%d advisory finding%s", s.AdvisoryFindings, plural(s.AdvisoryFindings))
	}
	parts := []Part{spec, criteria, checks, review}
	var sum float64
	for _, p := range parts {
		sum += p.Points
	}
	n := int(math.Round(sum))
	return min(max(n, 0), 5), parts
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
