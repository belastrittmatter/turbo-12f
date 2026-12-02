package main

import (
	"errors"
	"strings"
	"testing"
)

func TestRepoAccessErrorSaysWhatToInstallInsteadOfGitsRefusal(t *testing.T) {
	t.Setenv("T12_GITHUB_APP_SLUG", "turbo-12f")
	raw := errors.New("git clone https://github.com/cone-labs/sproutdo.git /tmp/sproutdo: exit status 128\n" +
		"remote: Write access to repository not granted.\nfatal: unable to access 'https://github.com/cone-labs/sproutdo.git/': The requested URL returned error: 403")

	got := workerConfig{Repository: "cone-labs/sproutdo"}.repoAccessError(raw).Error()
	for _, want := range []string{"cone-labs/sproutdo", "install", "https://github.com/apps/turbo-12f/installations/new", "on cone-labs"} {
		if !strings.Contains(got, want) {
			t.Errorf("message %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "403") || strings.Contains(got, "exit status") {
		t.Errorf("message %q still carries git's raw output", got)
	}

	shared := workerConfig{Repository: "cone-labs/sproutdo", SharedToken: true}.repoAccessError(raw).Error()
	if !strings.Contains(shared, "factory's own GitHub token") || strings.Contains(shared, "install") {
		t.Errorf("shared-token message %q should name the factory's token, not the App", shared)
	}

	other := errors.New("git fetch --all --prune: exit status 128\nfatal: couldn't find remote ref")
	if got := (workerConfig{Repository: "cone-labs/sproutdo"}).repoAccessError(other); got != other {
		t.Errorf("an unrelated git failure was rewritten: %v", got)
	}
}
