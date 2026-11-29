// Package projectenvtest gives a test the master key the project-variable store needs.
package projectenvtest

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

// UseKey puts a fresh master key in the environment of the test (T12_PROJECT_ENV_KEY) and returns it. Like
// t.Setenv it cannot be used by a parallel test.
func UseKey(t testing.TB) string {
	t.Helper()
	key := projectenv.GenerateKey()
	t.Setenv(projectenv.KeyEnv, key)
	return key
}
