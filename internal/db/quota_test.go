package db

import (
	"errors"
	"testing"
)

// Neon answers a spent free-plan quota with a 5xx on every request. Retrying only burns time on each page load,
// so it must surface as ErrQuota and never as ErrTransient.
func TestSpentNeonQuotaIsNotRetried(t *testing.T) {
	err := error(&Error{Status: 503, Message: "Your account or project has exceeded the quota. Upgrade your plan to increase limits."})
	if !errors.Is(err, ErrQuota) {
		t.Fatal("quota error is not ErrQuota")
	}
	if errors.Is(err, ErrTransient) {
		t.Fatal("quota error is retried as transient")
	}
	if errors.Is(&Error{Status: 503, Message: "compute is waking up"}, ErrQuota) {
		t.Fatal("an ordinary 503 is mistaken for a spent quota")
	}
}
