package rolecontext_test

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func writeTestPNG(t *testing.T, dir, name string) string {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(1, 1, color.RGBA{R: 120, G: 60, B: 220, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestStartImageOnlyAnswerConfirmAndPreservedRefs(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	repo := productRepo(t, "main")
	tmp := t.TempDir()
	imgA := writeTestPNG(t, tmp, "mockup-a.png")
	imgB := writeTestPNG(t, tmp, "mockup-b.png")

	turnOneNoMusts := args(t, turn1, set("must_haves", map[string]any{}))
	turnTwoAllMusts := args(t, turn1, withMustHaves(t, turn2Musts), func(m map[string]any) {
		mh := m["must_haves"].(map[string]any)
		mh["goal"] = map[string]any{"text": "A blog for the bakery", "quote": request}
	})

	var seenImages [][]omprpc.Image
	f := &fakeHarness{t: t, turns: [][]map[string]any{{turnOneNoMusts}, {turnTwoAllMusts}}}
	opts := rolecontext.Options{
		Harness:      rolecontext.HarnessOmp,
		Images:       []string{imgA, imgB},
		BunBin:       "bun",
		RealHome:     t.TempDir(),
		Session: func(s omprpc.Spec) omprpc.Outcome {
			seenImages = append(seenImages, slices.Clone(s.Images))
			return f.session(s)
		},
	}

	res, err := rolecontext.Start(h, "req-img-1", "", opts)
	if err != nil {
		t.Fatalf("Start image-only: %v", err)
	}
	if res.Turn != 1 {
		t.Fatalf("turn = %d, want 1", res.Turn)
	}
	if len(seenImages) != 1 || len(seenImages[0]) != 2 {
		t.Fatalf("model received images = %#v, want 2 images on turn 1", seenImages)
	}
	if seenImages[0][0].Name != "mockup-a.png" || seenImages[0][1].Name != "mockup-b.png" {
		t.Fatalf("image order/names mismatch: %#v", seenImages[0])
	}

	view, err := rolecontext.View(h, "req-img-1")
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if len(view.Messages) < 2 || len(view.Messages[0].Images) != 2 {
		t.Fatalf("view messages = %#v, want 2 images on turn 1 message", view.Messages)
	}
	for _, im := range view.Messages[0].Images {
		if err := h.VerifyRef("req-img-1", im.Ref); err != nil {
			t.Fatalf("VerifyRef(%s): %v", im.Ref.Path, err)
		}
	}

	events, err := h.Events("req-img-1")
	if err != nil {
		t.Fatal(err)
	}
	var foundOpened, foundInput bool
	for _, ev := range events {
		if ev.Type == record.EvRequestOpened {
			title, _ := ev.Detail["title"].(string)
			if title == "" {
				t.Fatal("EvRequestOpened missing fallback title for image-only start")
			}
			foundOpened = true
		}
		if ev.Type == record.EvInput {
			rawImgs, ok := ev.Detail["images"].([]any)
			if !ok || len(rawImgs) != 2 {
				t.Fatalf("EvInput images = %#v, want 2 refs", ev.Detail["images"])
			}
			foundInput = true
		}
	}
	if !foundOpened || !foundInput {
		t.Fatalf("missing expected events opened=%v input=%v", foundOpened, foundInput)
	}

	answerOpts := opts
	answerOpts.Images = nil
	if _, err := rolecontext.Answer(h, "req-img-1", request+" "+answerText, answerOpts); err != nil {
		t.Fatalf("Answer turn 2: %v", err)
	}
	if len(seenImages) != 2 || len(seenImages[1]) != 0 {
		t.Fatalf("turn 2 should not resend turn 1 images as live binary input: %#v", seenImages)
	}

	if _, err := rolecontext.Confirm(h, "req-img-1", "alice@example.com", repo); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	confirmed, err := spec.LoadAt(repo, rolecontext.StagingBranch, "bakery-blog")
	if err != nil {
		t.Fatalf("spec.LoadAt: %v", err)
	}
	if len(confirmed.Attachments) != 2 || confirmed.Attachments[0].Name != "mockup-a.png" {
		t.Fatalf("confirmed spec attachments = %#v, want 2 preserved refs", confirmed.Attachments)
	}
}

func TestStartRejectsInvalidImagesBeforeMutatingRequest(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	tmp := t.TempDir()
	fakePNG := filepath.Join(tmp, "not-an-image.png")
	if err := os.WriteFile(fakePNG, []byte("plain text pretending to be png"), 0o600); err != nil {
		t.Fatal(err)
	}

	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	_, err := rolecontext.Start(h, "req-bad-img", "Use this image", rolecontext.Options{
		Harness: rolecontext.HarnessOmp,
		Images:  []string{fakePNG},
		Session: f.session,
	})
	if err == nil {
		t.Fatal("expected validation error for spoofed png")
	}
	if _, statErr := os.Stat(h.RequestDir("req-bad-img")); !os.IsNotExist(statErr) {
		t.Fatalf("request dir should not exist after failed validation; statErr=%v", statErr)
	}
}

func TestStartEmptyTextAndZeroImagesRejected(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	if _, err := rolecontext.Start(h, "req-empty", "   ", rolecontext.Options{Harness: rolecontext.HarnessOmp}); err == nil {
		t.Fatal("expected error for empty text with zero images")
	}
}

func TestStartAgyHarnessRejectsImagesExplicitly(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	tmp := t.TempDir()
	img := writeTestPNG(t, tmp, "screen.png")

	_, err := rolecontext.Start(h, "req-agy-img", "", rolecontext.Options{
		Harness:  rolecontext.HarnessAgy,
		Images:   []string{img},
		RealHome: t.TempDir(),
	})
	if err == nil {
		t.Fatal("expected explicit error for agy harness with images")
	}
	if !strings.Contains(strings.ToLower(err.Error()), "image") {
		t.Fatalf("error %q should mention image incompatibility", err)
	}
}

func TestResumeReloadsAttachedTurnImages(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	tmp := t.TempDir()
	img := writeTestPNG(t, tmp, "retry.png")

	calls := 0
	var resumedImages []omprpc.Image
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	opts := rolecontext.Options{
		Harness:  rolecontext.HarnessOmp,
		Images:   []string{img},
		RealHome: t.TempDir(),
		Session: func(s omprpc.Spec) omprpc.Outcome {
			calls++
			if calls == 1 {
				return omprpc.Outcome{Status: omprpc.StatusError, Detail: "transient failure"}
			}
			resumedImages = slices.Clone(s.Images)
			return f.session(s)
		},
	}

	if _, err := rolecontext.Start(h, "req-resume-img", request, opts); err == nil {
		t.Fatal("expected first call to fail")
	}
	resumeOpts := opts
	resumeOpts.Images = nil
	if _, err := rolecontext.Answer(h, "req-resume-img", "", resumeOpts); err != nil {
		t.Fatalf("resume Answer: %v", err)
	}
	if len(resumedImages) != 1 || resumedImages[0].Name != "retry.png" || len(resumedImages[0].Data) == 0 {
		t.Fatalf("resumed images = %#v, want retry.png payload preserved", resumedImages)
	}
}

func TestStartWithGitHubIssueAndImagesPersistsBothEvidenceAndPassesToModel(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	tmp := t.TempDir()
	img := writeTestPNG(t, tmp, "mockup-a.png")
	issue := ghissue.Issue{
		Ref:    "acme/bakery#17",
		URL:    "https://github.com/acme/bakery/issues/17",
		Repo:   "acme/bakery",
		Number: 17,
		Title:  "Add sourdough pre-order page",
		Body:   "I want a blog for my bakery where customers see weekend sourdough batches.",
		State:  "open",
		Author: "baker",
	}
	snap, err := issue.SnapshotJSON()
	if err != nil {
		t.Fatal(err)
	}

	var seenImages []omprpc.Image
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	opts := rolecontext.Options{
		Harness:  rolecontext.HarnessOmp,
		Images:   []string{img},
		RealHome: t.TempDir(),
		Issue: &rolecontext.IssueInput{
			Ref:       issue.Ref,
			URL:       issue.URL,
			Title:     issue.Title,
			State:     issue.State,
			Author:    issue.Author,
			InputText: issue.FormatInput("Match the attached wireframe"),
			Snapshot:  snap,
		},
		Session: func(s omprpc.Spec) omprpc.Outcome {
			seenImages = slices.Clone(s.Images)
			return f.session(s)
		},
	}

	if _, err := rolecontext.Start(h, "req-issue-img", "", opts); err != nil {
		t.Fatalf("Start with issue and image: %v", err)
	}
	if len(seenImages) != 1 || seenImages[0].Name != "mockup-a.png" {
		t.Fatalf("seenImages = %#v, want mockup-a.png", seenImages)
	}
	if !strings.Contains(f.specs[0].Prompt, "weekend sourdough batches") || !strings.Contains(f.specs[0].Prompt, "mockup-a.png") {
		t.Fatalf("prompt missing issue text or image summary")
	}
	if probs := h.Verify("req-issue-img"); len(probs) != 0 {
		t.Fatalf("home.Verify failed: %v", probs)
	}

	evs, err := h.Events("req-issue-img")
	if err != nil {
		t.Fatal(err)
	}
	var sawIssueEv, sawImgEv, sawInputBoth bool
	for _, ev := range evs {
		if ev.Type == record.EvEvidence {
			name, _ := ev.Detail["name"].(string)
			if name == "github-issue.json" {
				sawIssueEv = true
			}
			if name == "context-mockup-a.png" {
				sawImgEv = true
			}
		}
		if ev.Type == record.EvInput {
			ref, _ := ev.Detail["issue"].(string)
			imgs, _ := ev.Detail["images"].([]any)
			if ref == "acme/bakery#17" && len(imgs) == 1 {
				sawInputBoth = true
			}
		}
	}
	if !sawIssueEv || !sawImgEv || !sawInputBoth {
		t.Fatalf("missing combined evidence/input fields: issueEv=%v imgEv=%v inputBoth=%v", sawIssueEv, sawImgEv, sawInputBoth)
	}
	var decoded ghissue.Issue
	if err := json.Unmarshal(snap, &decoded); err != nil || decoded.Ref != issue.Ref {
		t.Fatalf("unexpected snapshot: err=%v decoded=%+v", err, decoded)
	}
}
