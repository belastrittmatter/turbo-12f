package delivery_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/delivery"
)

func TestAnUnknownAdapterNameExits2(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	code := delivery.Main("gitea", []string{"create-pr"}, common.Env{Stderr: &stderr})
	if code != 2 || !strings.Contains(stderr.String(), "gitea") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestHelpExitsZeroAndWritesNoReport(t *testing.T) {
	t.Parallel()
	for _, adapter := range []string{"github", "gitlab", "bitbucket", "asana"} {
		command := map[string]string{"github": "create-pr", "gitlab": "create-mr", "bitbucket": "create-pr", "asana": "complete"}[adapter]
		var stderr bytes.Buffer
		code := delivery.Main(adapter, []string{command, "-h"}, common.Env{Stderr: &stderr})
		if code != 0 || !strings.Contains(stderr.String(), "-home") {
			t.Errorf("%s: exit %d, stderr %q", adapter, code, stderr.String())
		}
	}
}
