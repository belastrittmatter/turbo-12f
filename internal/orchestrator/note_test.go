package orchestrator

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func TestStopContextDeduplicatesBothContainmentDirections(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name             string
		reason, findings string
		want             string
	}{
		{
			name:     "reason already contains findings",
			reason:   "qc stopped twice:\nlint failed",
			findings: "lint failed",
			want:     "Why the lane stopped (qc):\nqc stopped twice:\nlint failed",
		},
		{
			name:     "findings already contains reason",
			reason:   "lint failed",
			findings: "- [blocking] lint failed in src/app.ts",
			want:     "Why the lane stopped (qc):\n- [blocking] lint failed in src/app.ts",
		},
		{
			name:     "distinct reason and findings combine",
			reason:   "qc used all 3 fix attempts",
			findings: "TestCheckout expected 200",
			want:     "Why the lane stopped (qc):\nqc used all 3 fix attempts\nTestCheckout expected 200",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ev := record.Event{
				Step:   QC,
				Type:   record.EvProblem,
				Detail: map[string]any{"reason": tc.reason, "findings": tc.findings},
			}
			if got := stopContext(ev); got != tc.want {
				t.Fatalf("stopContext() = %q, want %q", got, tc.want)
			}
		})
	}
}
