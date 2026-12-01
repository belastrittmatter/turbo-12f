package codereview_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
)

func TestTheEngineerBriefNamesTheBlockingReviewRulesForItsFiles(t *testing.T) {
	t.Parallel()
	brief, err := codereview.BlockingBrief([]string{"src/worker/routes/tasks.ts"}, "", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief, "sec-origin: A write route") {
		t.Fatalf("the brief does not name the Origin rule code review blocks on:\n%s", brief)
	}
	if strings.Contains(brief, "sec-input-bounds") {
		t.Fatalf("the brief names a should-fix rule as if it blocked:\n%s", brief)
	}
	if none, err := codereview.BlockingBrief([]string{"README.md"}, "", t.TempDir()); err != nil || none != "" {
		t.Fatalf("a change outside every pack got a brief %q, %v", none, err)
	}
}
