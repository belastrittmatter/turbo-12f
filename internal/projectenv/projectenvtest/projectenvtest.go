package projectenvtest

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
)

func UseKey(t testing.TB) string {
	t.Helper()
	key := projectenv.GenerateKey()
	t.Setenv(projectenv.KeyEnv, key)
	return key
}
