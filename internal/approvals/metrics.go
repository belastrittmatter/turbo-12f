package approvals

import (
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func noteAsked(a Approval) {
	if metrics.Default() == nil {
		return
	}
	asked, err := time.Parse(time.RFC3339, a.AskedAt)
	if err != nil {
		return
	}
	metrics.RecordWait(metrics.ApprovalWait(a.ID, a.Request, a.Lane, a.Role, asked, time.Time{}, ""))
}

func noteDecided(h record.Home, id string, d Decision) {
	if metrics.Default() == nil {
		return
	}
	a, err := Get(h, id)
	if err != nil {
		return
	}
	asked, err := time.Parse(time.RFC3339, a.AskedAt)
	if err != nil {
		return
	}
	answered, err := time.Parse(time.RFC3339, d.At)
	if err != nil {
		answered = time.Now()
	}
	metrics.RecordWait(metrics.ApprovalWait(id, a.Request, a.Lane, a.Role, asked, answered, string(d.Decision)))
}
