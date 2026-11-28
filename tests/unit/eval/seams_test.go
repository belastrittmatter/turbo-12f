package eval_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/eval"
	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/served"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

func hasIssueRule(issues []eval.SeamIssue, rule string) bool {
	return slices.ContainsFunc(issues, func(i eval.SeamIssue) bool { return i.Rule == rule })
}

func setupSeamHomeWithSpec(t *testing.T, ch spec.Change) (record.Home, string, string, string) {
	t.Helper()
	repo := t.TempDir()
	runGitCmd(t, repo, "init")
	runGitCmd(t, repo, "config", "user.name", "Eval Test")
	runGitCmd(t, repo, "config", "user.email", "eval@example.com")
	if _, err := spec.Write(repo, ch); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, repo, "add", ".")
	runGitCmd(t, repo, "commit", "-m", "commit spec")
	commit := gitCommitFiles(t, repo, "spec ready", map[string]string{"src/app.ts": "export const ok = true;\n"})

	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	req := "req-seam"
	if _, err := h.Create(req, map[string]any{"title": ch.Title}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvSpecWritten, Detail: map[string]any{"change": ch.ID, "commit": commit, "draft": false}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvConfirmed, Detail: map[string]any{"change": ch.ID, "commit": commit, "by": "alice"}}); err != nil {
		t.Fatal(err)
	}
	return h, req, repo, commit
}

func twoReqChange() spec.Change {
	return spec.Change{
		ID:    "seam-change",
		Title: "Blog and RSS",
		Why:   "Deliver blog posts and RSS",
		Capabilities: []spec.Capability{
			{
				Name:  "posts",
				Story: "As a reader I want posts.",
				Requirements: []spec.Requirement{
					{
						ID:       "REQ-1",
						Title:    "Post list",
						Text:     "List posts.",
						Priority: spec.Must,
						Source:   spec.Said,
						Scenarios: []spec.Scenario{
							{ID: "SCN-1", Name: "list", Given: []string{"posts"}, When: []string{"GET /"}, Then: []string{"200"}},
							{ID: "SCN-2", Name: "empty", Given: []string{"none"}, When: []string{"GET /"}, Then: []string{"empty"}},
						},
					},
					{
						ID:       "REQ-2",
						Title:    "RSS feed",
						Text:     "Serve RSS.",
						Priority: spec.Must,
						Source:   spec.Said,
						Scenarios: []spec.Scenario{
							{ID: "SCN-3", Name: "rss", Given: []string{"posts"}, When: []string{"GET /rss"}, Then: []string{"xml"}},
						},
					},
				},
			},
		},
		Glossary: []spec.Term{{Term: "post", Meaning: "article"}},
	}
}

func writePlanStepDone(t *testing.T, h record.Home, req, lane string, p analyzer.Plan) string {
	t.Helper()
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := h.Evidence(req, lane, analyzer.Role, "plan-"+lane+".json", raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{
		Lane: lane, Step: orchestrator.Analyze, Type: record.EvStepDone,
		Detail: map[string]any{"by": "orchestrator", "plan": ref.Path, "plan_sha256": ref.SHA256},
	}); err != nil {
		t.Fatal(err)
	}
	canon, err := store.Canonical(p)
	if err != nil {
		t.Fatal(err)
	}
	return store.SHA256(canon)
}

func TestContextToPlanSeam(t *testing.T) {
	t.Parallel()
	ch := twoReqChange()

	t.Run("valid confirmed spec and acyclic full-coverage DAG", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1", "SCN-1", "SCN-2"}, "depends_on": []string{},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t2", "criteria": []string{"REQ-2", "SCN-3"}, "depends_on": []string{"t1"},
		}})
		if issues := eval.CheckContextToPlanSeam(h, req); len(issues) != 0 {
			t.Fatalf("unexpected issues: %+v", issues)
		}
	})

	t.Run("catches empty DAG, dropped criterion, and cyclic DAG", func(t *testing.T) {
		t.Parallel()
		hEmpty, reqEmpty, _, _ := setupSeamHomeWithSpec(t, ch)
		if issues := eval.CheckContextToPlanSeam(hEmpty, reqEmpty); !hasIssueRule(issues, "empty-dag") {
			t.Fatalf("issues = %+v, want empty-dag", issues)
		}

		hDrop, reqDrop, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = hDrop.Append(reqDrop, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1", "SCN-1"}, "depends_on": []string{"t2"},
		}})
		_, _ = hDrop.Append(reqDrop, record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t2", "criteria": []string{"REQ-1"}, "depends_on": []string{"t1"},
		}})
		issues := eval.CheckContextToPlanSeam(hDrop, reqDrop)
		if !hasIssueRule(issues, "dag-cycle") || !hasIssueRule(issues, "missing-criterion-coverage") {
			t.Fatalf("issues = %+v, want dag-cycle and missing-criterion-coverage", issues)
		}
	})
}

func TestSplitSeam(t *testing.T) {
	t.Parallel()
	ch := twoReqChange()

	t.Run("valid multi-unit partition without notes", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1", "SCN-1", "SCN-2", "REQ-2", "SCN-3"},
		}})
		writePlanStepDone(t, h, req, "t1", analyzer.Plan{
			Approach:       "Split posts and RSS",
			EstimatedLines: 300,
			Split: []analyzer.Part{
				{ID: "t1-1", Title: "Posts", Criteria: []string{"REQ-1", "SCN-1", "SCN-2"}},
				{ID: "t1-2", Title: "RSS", Criteria: []string{"REQ-2", "SCN-3"}, DependsOn: []string{"t1-1"}},
			},
		})
		_, _ = h.Append(req, record.Event{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-1", "parent": "t1", "criteria": []string{"REQ-1", "SCN-1", "SCN-2"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1-2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-2", "parent": "t1", "criteria": []string{"REQ-2", "SCN-3"}, "depends_on": []string{"t1-1"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{
			"into": []string{"t1-1", "t1-2"},
		}})
		if issues := eval.CheckSplitSeam(h, req); len(issues) != 0 {
			t.Fatalf("unexpected issues: %+v", issues)
		}
	})

	t.Run("valid single-unit seam split conserving scenario with notes (313aee8)", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1", "SCN-1", "SCN-2"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-1", "parent": "t1", "criteria": []string{"REQ-1", "SCN-1"}, "notes": "DB query and list route",
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1-2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-2", "parent": "t1", "criteria": []string{"SCN-2"}, "depends_on": []string{"t1-1"}, "notes": "Empty state template and scenario",
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{
			"into": []string{"t1-1", "t1-2"},
		}})
		if issues := eval.CheckSplitSeam(h, req); len(issues) != 0 {
			t.Fatalf("unexpected issues: %+v", issues)
		}
	})

	t.Run("catches dropped scenario, missing notes, child mismatch, and corrupt plan blob", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1", "SCN-1", "SCN-2"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Analyze, Type: record.EvStepDone, Detail: map[string]any{
			"plan": "blobs/missing.json", "plan_sha256": "deadbeef",
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1-1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-1", "parent": "t1", "criteria": []string{"REQ-1", "SCN-1"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1-2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-2", "parent": "t1", "criteria": []string{"REQ-1"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvLaneSplit, Detail: map[string]any{
			"into": []string{"t1-1", "t1-2", "t1-missing"},
		}})
		issues := eval.CheckSplitSeam(h, req)
		for _, want := range []string{"invalid-plan-blob", "split-child-mismatch", "split-scenario-dropped", "split-missing-notes"} {
			if !hasIssueRule(issues, want) {
				t.Errorf("issues = %+v, want rule %q", issues, want)
			}
		}
	})
}

func TestSendBackAndWaiverSeam(t *testing.T) {
	t.Parallel()
	ch := twoReqChange()
	dcSum := sha256.Sum256([]byte("engineer\ndiff-cap"))
	dcHash := hex.EncodeToString(dcSum[:8])

	t.Run("valid send-backs, repeat free=true, diff-cap, waiver approval, and turbo bypass", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t2", "criteria": []string{"REQ-2"},
		}})
		waiverKey := writePlanStepDone(t, h, req, "t1", analyzer.Plan{
			Approach: "Needs waiver", SizeWaiver: "Cohesive migration across schema and handlers", EstimatedLines: 310,
		})
		_, _ = h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": mergepolicy.DiffCapWaiver, "patch_id": waiverKey, "would_wait": false,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: orchestrator.EvParked, Detail: map[string]any{
			"waiting_for": mergepolicy.DiffCapWaiver,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: mergepolicy.EvApproval, Detail: map[string]any{
			"rule": mergepolicy.DiffCapWaiver, "patch_id": waiverKey, "by": "alice",
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepDone, Detail: map[string]any{"by": "orchestrator"}})

		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": "code-review", "to": orchestrator.Engineer, "kind": "fix-attempt", "hash": "cr1", "free": false,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": "code-review", "to": orchestrator.Analyze, "kind": "retry-token", "hash": "h1", "free": false,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": "code-review", "to": orchestrator.Analyze, "kind": "retry-token", "hash": "h1", "free": true,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t2", Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": "engineer", "to": orchestrator.Analyze, "kind": "retry-token", "hash": dcHash, "free": true, "size_cap": true,
		}})

		t2Key := writePlanStepDone(t, h, req, "t2", analyzer.Plan{
			Approach: "Turbo bypass", SizeWaiver: "Single generated asset", EstimatedLines: 260,
		})
		_, _ = h.Append(req, record.Event{Lane: "t2", Step: orchestrator.Engineer, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": mergepolicy.DiffCapWaiver, "patch_id": t2Key, "would_wait": true,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t2", Step: orchestrator.Engineer, Type: record.EvStepDone, Detail: map[string]any{"by": "orchestrator"}})

		if issues := eval.CheckSendBackAndWaiverSeam(h, req, 2); len(issues) != 0 {
			t.Fatalf("unexpected issues: %+v", issues)
		}
	})

	t.Run("catches route, repeat-hash, third repeat, diff-cap, token budget, and waiver violations", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1"},
		}})
		writePlanStepDone(t, h, req, "t1", analyzer.Plan{
			Approach: "Waiver test", SizeWaiver: "Justification", EstimatedLines: 300,
		})
		_, _ = h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": mergepolicy.DiffCapWaiver, "patch_id": "stale-key", "would_wait": true,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: orchestrator.EvParked, Detail: map[string]any{
			"waiting_for": mergepolicy.DiffCapWaiver,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": "code-review", "to": orchestrator.Engineer, "kind": "retry-token", "hash": "bad", "free": false,
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": "engineer", "to": orchestrator.Analyze, "kind": "retry-token", "hash": "unnormalized", "free": false, "size_cap": true,
		}})
		for range 3 {
			_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvSendBack, Detail: map[string]any{
				"from": "qc", "to": orchestrator.Analyze, "kind": "retry-token", "hash": "dup", "free": false,
			}})
		}

		issues := eval.CheckSendBackAndWaiverSeam(h, req, 1)
		for _, want := range []string{
			"diffcap-waiver-patch-mismatch",
			"diffcap-waiver-turbo-parked",
			"invalid-sendback-route",
			"diffcap-not-normalized",
			"diffcap-not-free",
			"repeat-hash-not-free",
			"repeat-hash-third-sendback",
			"retry-tokens-exceeded",
		} {
			if !hasIssueRule(issues, want) {
				t.Errorf("issues = %+v, want rule %q", issues, want)
			}
		}

		hUnapp, reqUnapp, _, _ := setupSeamHomeWithSpec(t, ch)
		_, _ = hUnapp.Append(reqUnapp, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{"id": "t1"}})
		unappKey := writePlanStepDone(t, hUnapp, reqUnapp, "t1", analyzer.Plan{
			Approach: "Needs approval", SizeWaiver: "Single cohesive change", EstimatedLines: 280,
		})
		_, _ = hUnapp.Append(reqUnapp, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: mergepolicy.EvMatch, Detail: map[string]any{
			"rule": mergepolicy.DiffCapWaiver, "patch_id": unappKey, "would_wait": false,
		}})
		_, _ = hUnapp.Append(reqUnapp, record.Event{Lane: "t1", Step: orchestrator.Engineer, Type: record.EvStepDone, Detail: map[string]any{"by": "orchestrator"}})
		if unappIssues := eval.CheckSendBackAndWaiverSeam(hUnapp, reqUnapp, 2); !hasIssueRule(unappIssues, "diffcap-waiver-unapproved-completion") {
			t.Fatalf("issues = %+v, want diffcap-waiver-unapproved-completion", unappIssues)
		}
	})
}

func TestReleaseBisectSeam(t *testing.T) {
	t.Parallel()
	ch := twoReqChange()

	t.Run("valid failing release proofs and bisect fix lane", func(t *testing.T) {
		t.Parallel()
		h, req, _, commit := setupSeamHomeWithSpec(t, ch)
		_, _ = h.Append(req, record.Event{Lane: "t1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1", "criteria": []string{"REQ-1", "SCN-1"},
		}})
		proof := served.Proof{
			ID: "explorer-abc123", Title: "Broken back link", Recipe: `curl -fs "$APP/"`, Expect: "500",
		}
		ref, err := served.KeepProofs(h, req, orchestrator.ReleaseLane, "qc-explorer", commit, []served.Proof{proof})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.WriteReport(record.RoleReport{
			Role: "qc-explorer", Request: req, Lane: orchestrator.ReleaseLane, Step: "explore", Verdict: record.Fail,
			Did:      []string{"Explored release candidate"},
			Next:     "Bisect to find the introducing lane",
			Evidence: []record.Ref{ref},
			Findings: []record.Finding{{ID: proof.ID, Severity: record.Blocking, Rule: "explore", Message: "500 on Back link"}},
			Started:  time.Now(), Ended: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		_, _ = h.Append(req, record.Event{Lane: "t1-rf1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "t1-rf1", "parent": "t1", "fixes": proof.ID, "criteria": []string{"REQ-1", "SCN-1"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "t1-rf1", Step: orchestrator.Analyze, Type: orchestrator.EvSendBack, Detail: map[string]any{
			"from": orchestrator.ReleaseLane, "to": orchestrator.Analyze, "kind": "retry-token", "free": false, "hash": proof.ID,
		}})
		if issues := eval.CheckReleaseBisectSeam(h, req); len(issues) != 0 {
			t.Fatalf("unexpected issues: %+v", issues)
		}
	})

	t.Run("catches missing release proofs, orphan fix lane, duplicate unmerged fix, and missing followup", func(t *testing.T) {
		t.Parallel()
		h, req, _, _ := setupSeamHomeWithSpec(t, ch)
		if _, err := h.WriteReport(record.RoleReport{
			Role: "red-team", Request: req, Lane: orchestrator.ReleaseLane, Step: "red-team", Verdict: record.Fail,
			Did:      []string{"Checked visitor access"},
			Next:     "Fix open admin endpoint",
			Findings: []record.Finding{{ID: "rt-1", Severity: record.Blocking, Rule: "visitor-auth", Message: "open admin"}},
			Started:  time.Now(), Ended: time.Now(),
		}); err != nil {
			t.Fatal(err)
		}
		_, _ = h.Append(req, record.Event{Lane: "missing-rf1", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "missing-rf1", "parent": "missing", "fixes": "rt-1", "criteria": []string{"REQ-1"},
		}})
		_, _ = h.Append(req, record.Event{Lane: "missing-rf2", Type: orchestrator.EvTaskAdded, Detail: map[string]any{
			"id": "missing-rf2", "parent": "missing", "fixes": "rt-1", "criteria": []string{"REQ-1"},
		}})
		issues := eval.CheckReleaseBisectSeam(h, req)
		for _, want := range []string{
			"release-missing-proofs",
			"release-orphan-fix-lane",
			"release-unlinked-fix-proof",
			"release-duplicate-fix-lane",
			"release-fix-missing-followup",
		} {
			if !hasIssueRule(issues, want) {
				t.Errorf("issues = %+v, want rule %q", issues, want)
			}
		}
	})
}
