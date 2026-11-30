package observer_test

import (
	"os"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

// These tests exercise what the Observer decides and hands to a fake t12, not whose credentials a job runs with
// (internal/ui/connections_test.go does that), so the factory's own credentials stand in for the Operator here. A regular user the Observer acts for connects their own (connectAI).
func TestMain(m *testing.M) {
	_ = os.Setenv(projectenv.KeyEnv, projectenv.GenerateKey())
	_ = os.Setenv("T12_SHARED_CREDENTIALS", "1")
	os.Exit(m.Run())
}
