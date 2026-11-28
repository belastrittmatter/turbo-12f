package spec_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func TestAttachmentsRoundTripAndBriefPreservation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	c := bakery()
	c.Attachments = []spec.Attachment{
		{
			Name:     "mockup.png",
			MIMEType: "image/png",
			Path:     "evidence/0001-context-mockup.png",
			SHA256:   "deadbeef",
			Bytes:    1234,
			Turn:     1,
		},
	}

	written, err := spec.Write(dir, c)
	if err != nil {
		t.Fatalf("spec.Write: %v", err)
	}
	wantRel := spec.ChangeDir(c.ID) + "/attachments.json"
	if !slices.Contains(written, wantRel) {
		t.Fatalf("written = %v, missing %s", written, wantRel)
	}

	got, err := spec.Load(dir, c.ID)
	if err != nil {
		t.Fatalf("spec.Load: %v", err)
	}
	if !slices.Equal(got.Attachments, c.Attachments) {
		t.Fatalf("loaded attachments = %#v, want %#v", got.Attachments, c.Attachments)
	}

	brief := spec.Brief(got)
	if !strings.Contains(brief, "evidence/0001-context-mockup.png") || !strings.Contains(brief, "mockup.png") {
		t.Fatalf("spec.Brief missing visual reference details:\n%s", brief)
	}

	plainProblems := spec.LintPlain(spec.Plain(got))
	if len(plainProblems) > 0 {
		t.Fatalf("unexpected plain lint problems: %v", plainProblems)
	}
}
