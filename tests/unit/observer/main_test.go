package observer_test

import (
	"os"
	"testing"
)

// These tests exercise what the Observer decides and hands to a fake t12, not whose credentials a job runs with
// (internal/ui/connections_test.go does that), so the factory's own credentials are allowed here.
func TestMain(m *testing.M) {
	_ = os.Setenv("T12_SHARED_CREDENTIALS", "1")
	os.Exit(m.Run())
}
