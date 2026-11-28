package ghissue_test

import (
	"context"
	"errors"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
)

func TestParseRefRejectsLeadingHyphenOwnerAndRepo(t *testing.T) {
	t.Parallel()

	for _, bad := range []string{
		"-acme/repo#1",
		"acme/-repo#1",
		"-acme/-repo#1",
		"https://github.com/-acme/repo/issues/1",
		"https://github.com/acme/-repo/issues/1",
		"./repo#1",
		"../repo#1",
		"acme/..#1",
	} {
		_, err := ghissue.ParseRef(bad)
		if err == nil {
			t.Errorf("ParseRef(%q) = nil error, want KindInvalid", bad)
			continue
		}
		var gerr *ghissue.Error
		if !errors.As(err, &gerr) || gerr.Kind != ghissue.KindInvalid {
			t.Errorf("ParseRef(%q) error = %v, want KindInvalid", bad, err)
		}
	}

	for _, badRepo := range []string{"-acme/repo", "acme/-repo", "../repo"} {
		if _, err := ghissue.ParseRefInRepo("#1", badRepo); err == nil {
			t.Errorf("ParseRefInRepo(#1, %q) = nil error, want rejection", badRepo)
		}
		if _, err := ghissue.ListIssuesWith(context.Background(), func(context.Context, ...string) (string, string, error) {
			t.Fatalf("gh runner must not be called for invalid repo %q", badRepo)
			return "", "", nil
		}, badRepo, "open", "", 10); err == nil {
			t.Errorf("ListIssuesWith(%q) = nil error, want rejection", badRepo)
		}
	}

	if !ghcli.ValidNamePart("acme-1") || ghcli.ValidNamePart("-acme") || ghcli.ValidNamePart(".") || ghcli.ValidNamePart("..") {
		t.Fatal("ghcli.ValidNamePart did not match expected boundary behavior")
	}
	if got, err := ghissue.ParseRef("acme-1/my-repo#9"); err != nil || got.String() != "acme-1/my-repo#9" {
		t.Fatalf("valid non-leading hyphen ref failed: got=%+v err=%v", got, err)
	}
}
