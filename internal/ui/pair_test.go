package ui

import (
	"fmt"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// The unpredicted finding goes on with a full stop right after the second file name; the name must not keep it, or
// the evidence handler refuses it and the "after" image never loads.
func TestPairOfUnpredictedFindingKeepsCleanFileNames(t *testing.T) {
	msg := fmt.Sprintf("%s at %s after %q (%s) looks different from staging, and the plan did not predict it: before %s, after %s. "+
		"Either the change is wanted (the plan names the screen) or it is a side effect to undo.",
		"post-page", "375x812", "a customer opens the post page", "BLOG-SC-002",
		"evidence/0548-before-BLOG-SC-002--1-post-page--375x812.png", "evidence/0445-ui-t1-BLOG-SC-002--1-post-page--375x812.png")
	p, ok := pairOf(record.Finding{Rule: "ui-unpredicted", Message: msg})
	if !ok || p.Predicted || p.Before != "0548-before-BLOG-SC-002--1-post-page--375x812.png" || p.After != "0445-ui-t1-BLOG-SC-002--1-post-page--375x812.png" {
		t.Fatalf("names: %+v", p)
	}
	if p.Screen != "post-page" || p.Width != 375 || p.Height != 812 || !evidenceRe.MatchString(p.After) {
		t.Errorf("screen and size: %+v", p)
	}
	if want := `post-page at 375x812 after "a customer opens the post page" (BLOG-SC-002) looks different from staging, and the plan did not predict it`; p.What != want {
		t.Errorf("what: %q", p.What)
	}
}

func TestPairOfPredictedFinding(t *testing.T) {
	p, ok := pairOf(record.Finding{Rule: "ui-predicted", Message: "home at 1280x800 changed, as the plan predicted: before evidence/0001-b.webp, after evidence/0002-a.webp"})
	if !ok || !p.Predicted || p.What != "home at 1280x800" || p.Screen != "home" || p.Width != 1280 || p.Before != "0001-b.webp" || p.After != "0002-a.webp" {
		t.Fatalf("%+v", p)
	}
	if _, ok := pairOf(record.Finding{Rule: "ui-new", Message: "new screen shot: before evidence/a.png, after evidence/b.png"}); ok {
		t.Error("a new screen is not a pair")
	}
}
