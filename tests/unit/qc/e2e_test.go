package qc_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/e2e"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func bakeryChange() spec.Change {
	return spec.Change{Capabilities: []spec.Capability{{Name: "posts", Story: "As a customer, I want posts, so that I know.", Requirements: []spec.Requirement{
		{ID: "BLOG-REQ-001", Scenarios: []spec.Scenario{{ID: "BLOG-SC-001", Name: "Newest first",
			Given: []string{"3 posts published on 1, 2 and 3 May"}, When: []string{"a customer opens the home page"}, Then: []string{"the 3 May post is listed first", "the 1 May post is last"}}}},
	}}}}
}

func TestFeaturesAreOneFilePerScenarioInGherkin(t *testing.T) {
	t.Parallel()
	got := e2e.Features(bakeryChange(), nil)
	want := "Feature: posts\n  As a customer, I want posts, so that I know.\n\n  @BLOG-REQ-001 @BLOG-SC-001\n  Scenario: BLOG-SC-001 Newest first\n" +
		"    Given 3 posts published on 1, 2 and 3 May\n    When a customer opens the home page\n    Then the 3 May post is listed first\n    And the 1 May post is last\n"
	if len(got) != 1 || got["e2e/features/posts/BLOG-SC-001.feature"] != want {
		t.Fatalf("features %q", got)
	}
	if len(e2e.Features(bakeryChange(), []string{"OTHER"})) != 0 {
		t.Fatal("only the asked scenarios are rendered")
	}
}

func TestAFeatureFileMustBeTheSpecsScenarioByteForByte(t *testing.T) {
	features := e2e.Features(bakeryChange(), nil)
	path := "e2e/features/posts/BLOG-SC-001.feature"
	for name, c := range map[string]struct {
		files   map[string]string
		blocked string
	}{
		"generated": {map[string]string{path: features[path]}, ""},
		"edited":    {map[string]string{path: strings.Replace(features[path], "first", "anywhere", 1)}, path},
		"foreign":   {map[string]string{"e2e/features/posts/extra.feature": "Feature: x\n"}, "e2e/features/posts/extra.feature"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			for rel, text := range c.files {
				write(t, f.dir, rel, text)
			}
			commit(t, f.dir, "scenarios")
			in := f.input(t)
			in.Features = features
			res, err := qc.Run(in)
			if err != nil {
				t.Fatal(err)
			}
			var blocked []string
			for _, finding := range res.Findings {
				if finding.Rule == "qc-scenario-text" {
					blocked = append(blocked, finding.Path)
				}
			}
			if strings.Join(blocked, ",") != c.blocked {
				t.Fatalf("scenario-text findings on %v, want %q", blocked, c.blocked)
			}
		})
	}
}

func TestEachFailingScenarioIsABlockingFinding(t *testing.T) {
	report := `{"suites":[{"title":"posts","file":"e2e/features/posts/BLOG-SC-001.feature","suites":[{"title":"posts","specs":[` +
		`{"title":"BLOG-SC-001 Newest first","ok":false,"tests":[{"results":[{"status":"failed","error":{"message":"expected Rye to be first"}}]}]},` +
		`{"title":"home answers","ok":true,"tests":[]}]}]}]}`
	f := newFixture(t)
	write(t, f.dir, "e2e/features/home.feature", "Feature: home\n")
	write(t, f.dir, "src/app.ts", "export const a = 3\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Features = map[string]string{"e2e/features/home.feature": "Feature: home\n"}
	in.Commands.E2E = []string{"sh", "-c", "mkdir -p reports/e2e && printf '%s' '" + report + "' > reports/e2e/results.json; exit 1"}
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	s := step(t, res, qc.StepE2E)
	var msgs []string
	for _, finding := range res.Findings {
		if finding.Rule == "qc-e2e" && finding.Severity == record.Blocking {
			msgs = append(msgs, finding.Message)
		}
	}
	if res.Passed() || s.Status != qc.StatusFailed || s.Detail != "1 scenarios passed, 1 failed" || len(msgs) != 1 ||
		!strings.Contains(msgs[0], `"BLOG-SC-001 Newest first"`) || !strings.Contains(msgs[0], "expected Rye to be first") {
		t.Fatalf("step %+v, findings %v", s, msgs)
	}
	if step(t, res, qc.StepMutation).Status != qc.StatusSkipped {
		t.Fatal("mutation must not run on a candidate whose scenarios fail")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "reports")); !os.IsNotExist(err) {
		t.Fatalf("the report folder is left in the worktree: %v", err)
	}
}

func TestE2EIsSkippedWithoutFeatures(t *testing.T) {
	f := newFixture(t)
	write(t, f.dir, "src/app.ts", "export const a = 3\n")
	commit(t, f.dir, "feature")
	in := f.input(t)
	in.Commands.E2E = []string{"sh", "-c", "exit 1"}
	res, err := qc.Run(in)
	if err != nil || !res.Passed() || step(t, res, qc.StepE2E).Status != qc.StatusSkipped {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestUICaptureKeepsEveryShotAndRefusesAPageThatIsNotDeterministic(t *testing.T) {
	passing := `{"suites":[{"title":"posts","file":"e2e/features/posts/BLOG-SC-001.feature","specs":[{"title":"BLOG-SC-001 Newest first","ok":true,"tests":[]}]}]}`
	hash := func(s string) string { sum := sha256.Sum256([]byte(s)); return hex.EncodeToString(sum[:]) }
	shot := func(file, body string, stable bool) string {
		s := `{"scenario":"BLOG-SC-001","step":"a customer opens the home page","screen":"home","viewport":"375x812","file":"` + file +
			`","sha256":"` + hash(body) + `","stable":` + map[bool]string{true: "true", false: "false"}[stable] + `}`
		return "printf '%s' '" + body + "' > reports/ui-shots/" + file + "; echo '" + s + "' >> reports/ui-shots/shots.jsonl; "
	}
	maskedShot := func(file, body string) string {
		return strings.Replace(shot(file, body, true), `"stable":true`, `"stable":true,"masked":true`, 1)
	}
	for name, c := range map[string]struct {
		shots   string
		stale   bool
		status  string
		message string
	}{
		"stable":                        {shot("a.png", "png-a", true) + shot("b.png", "png-b", true), false, qc.StatusPassed, ""},
		"stale index of an earlier run": {shot("a.png", "png-a", true) + shot("b.png", "png-b", true), true, qc.StatusPassed, ""},
		"unstable":                      {shot("a.png", "png-a", true) + shot("b.png", "png-b", false), false, qc.StatusFailed, "not byte-identical"},
		"canvas masked":                 {shot("a.png", "png-a", true) + maskedShot("b.png", "png-b"), false, qc.StatusPassed, "3D/animated area excluded from the pixel compare"},
		"no shot":                       {"", false, qc.StatusFailed, "add 'e2e/t12/**/*.ts' to the step globs"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			features := e2e.Features(bakeryChange(), nil)
			for rel, text := range features {
				write(t, f.dir, rel, text)
			}
			commit(t, f.dir, "scenarios")
			in := f.input(t)
			if c.stale {
				write(t, f.dir, "reports/ui-shots/shots.jsonl", `{"scenario":"BLOG-SC-001","step":"a customer opens the home page","screen":"home","viewport":"375x812","file":"a.png","sha256":"`+hash("old-a")+`","stable":true}`+"\n")
			}
			in.Features = features
			in.Screens = []spec.Term{{Term: "home page", Meaning: "the newest posts", Screen: "home"}}
			in.Commands.E2E = []string{"sh", "-c", "mkdir -p reports/e2e reports/ui-shots && printf '%s' '" + passing + "' > reports/e2e/results.json; " + c.shots}
			res, err := qc.Run(in)
			if err != nil {
				t.Fatal(err)
			}
			s := step(t, res, qc.StepUICapture)
			var msgs []string
			for _, finding := range res.Findings {
				if finding.Rule == "qc-ui-capture" {
					msgs = append(msgs, finding.Message)
				}
			}
			if s.Status != c.status || (c.message == "") != (len(msgs) == 0) || (c.message != "" && !strings.Contains(strings.Join(msgs, "\n"), c.message)) {
				t.Fatalf("step %+v, findings %v", s, msgs)
			}
			if c.shots != "" {
				if len(res.Shots) != 2 {
					t.Fatalf("shots %+v", res.Shots)
				}
				blob, err := in.Home.ReadBlob(in.Request, res.Shots[1].Ref)
				if err != nil || string(blob) != "png-b" {
					t.Fatalf("the shot is not kept as evidence: %q %v", blob, err)
				}
			}
		})
	}
}

func TestAMaskedCanvasShotIsANoteAndNeverBlocksQC(t *testing.T) {
	passing := `{"suites":[{"title":"posts","file":"e2e/features/posts/BLOG-SC-001.feature","specs":[{"title":"BLOG-SC-001 Newest first","ok":true,"tests":[]}]}]}`
	sum := sha256.Sum256([]byte("png-a"))
	index := `{"scenario":"BLOG-SC-001","step":"a customer opens the home page","screen":"home","viewport":"375x812","file":"a.png","sha256":"` +
		hex.EncodeToString(sum[:]) + `","stable":true,"masked":true}`
	f := newFixture(t)
	features := e2e.Features(bakeryChange(), nil)
	for rel, text := range features {
		write(t, f.dir, rel, text)
	}
	commit(t, f.dir, "scenarios")
	in := f.input(t)
	in.Features = features
	in.Screens = []spec.Term{{Term: "home page", Meaning: "the newest posts", Screen: "home"}}
	in.Commands.E2E = []string{"sh", "-c", "mkdir -p reports/e2e reports/ui-shots && printf '%s' '" + passing + "' > reports/e2e/results.json; printf '%s' 'png-a' > reports/ui-shots/a.png; echo '" + index + "' >> reports/ui-shots/shots.jsonl"}
	res, err := qc.Run(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Blocking()) != 0 || step(t, res, qc.StepUICapture).Status != qc.StatusPassed {
		t.Fatalf("a masked shot blocked: %+v", res)
	}
	var notes []record.Finding
	for _, finding := range res.Findings {
		if finding.Rule == "qc-ui-capture" {
			notes = append(notes, finding)
		}
	}
	if len(notes) != 1 || notes[0].Severity != record.Note || !strings.Contains(notes[0].Message, "home at 375x812") {
		t.Fatalf("want one note naming the masked shot, got %+v", notes)
	}
}
