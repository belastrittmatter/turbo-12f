package cli

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// plainHeader is the rest of a `diff --git a/<path> b/<path>` line whose paths git did not quote.
var plainHeader = regexp.MustCompile(`^a/(.+) b/(.+)$`)

// skillFolders are the folders the verifier may fix: the product's verify skill and, when it has
// one, its formal verification skill.
func skillFolders(run model.Run) []string {
	record := model.Obj(run["verify_skill"])
	folders := []string{model.Str(record["path"])}
	if formal := model.Str(record["formal"]); formal != "" && formal != formalNone {
		folders = append(folders, formal)
	}
	return folders
}

// headerNames are the two paths of a `diff --git` line. Git quotes a path with a byte outside ASCII,
// a quote or a control character, so the line may be `"a/\303\251.go" "b/\303\251.go"`. ok is false
// for a line this does not read.
func headerNames(rest string) (names []string, ok bool) {
	if !strings.Contains(rest, `"`) {
		m := plainHeader.FindStringSubmatch(rest)
		if m == nil {
			return nil, false
		}
		return m[1:], true
	}
	var tokens [2]string
	if strings.HasPrefix(rest, `"`) {
		q, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return nil, false
		}
		tokens = [2]string{q, strings.TrimPrefix(rest[len(q):], " ")}
	} else if i := strings.LastIndex(rest, ` "`); i >= 0 {
		tokens = [2]string{rest[:i], rest[i+1:]}
	} else {
		return nil, false
	}
	for n, token := range tokens {
		if strings.HasPrefix(token, `"`) {
			var err error
			if token, err = strconv.Unquote(token); err != nil {
				return nil, false
			}
		}
		name, found := strings.CutPrefix(token, [2]string{"a/", "b/"}[n])
		if !found {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

// patchOutside are the files of patch that lie outside every skill folder. A `diff --git` line that
// headerNames cannot read is returned whole: a patch the core cannot place is refused.
func patchOutside(patch string, folders []string) []string {
	var outside []string
	for line := range strings.Lines(patch) {
		line = strings.TrimSuffix(line, "\n")
		rest, isHeader := strings.CutPrefix(line, "diff --git ")
		if !isHeader {
			continue
		}
		names, ok := headerNames(rest)
		if !ok {
			names = []string{line}
		}
		for _, file := range names {
			if (!ok || !model.Under(file, folders)) && !contains(outside, file) {
				outside = append(outside, file)
			}
		}
	}
	return outside
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

// verifierFeatures is the verifier's feature list as one line per feature, for the failure text and the report.
func verifierFeatures(args map[string]any) []string {
	var lines []string
	for _, f := range model.List(args["features"]) {
		feature := model.Obj(f)
		lines = append(lines, fmt.Sprintf("feature %v: %v — %v", feature["name"], feature["result"], feature["evidence"]))
	}
	return lines
}

// recordVerification is the verifier's `verification_done` under the run lock `act` holds. The
// outcome routes the run: pass to review, fail to a green repair with the verifier's summary as the
// failure text, blocked to a pause for a human. The patch is whatever the verifier changed in the
// skill folders: it is kept as evidence and never enters the candidate (the core commits it
// separately after `check`; not built yet), so a patch that touches anything else is refused.
func recordVerification(host stepHost, role, session string, args map[string]any, patch string, patchRef evidence.Ref, callRef evidence.Ref) error {
	run, e := host.run, host.env
	if phase := model.Str(run["phase"]); phase != "qc" {
		return fmt.Errorf("verification_done requires phase 'qc', run is %s", profile.Repr(phase))
	}
	if step := model.QCStepOf(run); step != model.QCVerifier {
		return fmt.Errorf("verification_done requires the QC step 'verifier', QC is at %s: static and the e2e verification pass first", profile.Repr(step))
	}
	if err := model.CheckBudgets(run); err != nil {
		return err
	}
	if err := requireProbes(run); err != nil {
		return err
	}
	if err := checkWorktree(e, run); err != nil {
		return err
	}
	commit := candidateCommit(run)
	head, err := e.Trees(model.Str(run["worktree"])).Head()
	if err != nil {
		return err
	}
	if head != commit {
		return errors.New("refusing verification: HEAD moved since the final step")
	}
	outcome, summary := model.Str(args["outcome"]), model.Str(args["summary"])
	features := model.List(args["features"])
	if outcome == "pass" {
		if len(features) == 0 {
			return errors.New("a passing verification must list the features it drove, at least the smoke feature")
		}
		for _, f := range features {
			if feature := model.Obj(f); feature["result"] != "pass" {
				return fmt.Errorf("a passing verification cannot list feature %v as %v: call outcome fail or blocked", feature["name"], feature["result"])
			}
		}
	}
	if outside := patchOutside(patch, skillFolders(run)); len(outside) > 0 {
		return fmt.Errorf("the verifier's patch changes %s outside the skill folders %s; only fixes to those never leave the verification",
			strings.Join(outside, ", "), strings.Join(skillFolders(run), ", "))
	}
	record := map[string]any{"status": map[string]string{"pass": "passed", "fail": "failed", "blocked": "blocked"}[outcome],
		"outcome": outcome, "commit": commit, "features": args["features"], "formal": args["formal"], "summary": summary,
		"call": callRef, "patch": nil, "at": model.NowS()}
	if patch != "" {
		record["patch"] = patchRef
		run["skill_patches"] = append(model.List(run["skill_patches"]), map[string]any{"commit": commit, "patch": patchRef, "role": role})
	}
	model.BumpOp(run)
	if err := model.BindSession(run, role, session); err != nil {
		return err
	}
	qc := model.Obj(run["qc"])
	qc["verifier"] = record
	detail := map[string]any{"commit": commit[:12], "outcome": outcome, "features": len(features), "skill_patch": patch != ""}
	switch outcome {
	case "pass":
		qc["step"] = model.QCReview
		if err := host.Save("verifier-passed", detail); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "verifier: passed on %s, %d feature(s); review next\n", commit[:12], len(features))
	case "fail":
		text := fmt.Sprintf("verifier: fail\nsummary: %s\n%s\n", summary, strings.Join(verifierFeatures(args), "\n"))
		ref, err := evidence.Write(host.home, model.TaskID(run), fmt.Sprintf("verifier-failed-%d.txt", model.Int(model.Obj(run["budgets"])["repairs_used"])+1), []byte(text))
		if err != nil {
			return err
		}
		record["report"] = ref
		if err := host.Save("verifier-failed", map[string]any{"commit": commit[:12], "step": "verifier", "output": lastChars(text, reportTailChars), "message": summary, "features": len(features)}); err != nil {
			return err
		}
		phase, err := sendBack(host, model.RepairFromVerification, ref, map[string]any{"verifier": true})
		if err != nil {
			return err
		}
		if phase == "paused" {
			fmt.Fprintf(e.stdout, "verifier: failed on %s (%v); the repair cap (%d) is exceeded, run paused for a human\n", commit[:12], ref["name"],
				model.Int(model.Obj(run["budgets"])["repair_cap"]))
		} else {
			fmt.Fprintf(e.stdout, "verifier: failed on %s; back to tdd at %s\n", commit[:12], repairStepText(run))
		}
	case "blocked":
		question := fmt.Sprintf("the verifier could not drive the candidate %s: %s Answer with what it needs (a service, a credential, a decision), then resume.", commit[:12], summary)
		if err := model.Pause(run, question, "verification-blocked"); err != nil {
			return err
		}
		if err := host.Save("human-contact", map[string]any{"question": question, "kind": "verification-blocked"}); err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "verifier: blocked on %s; run paused for a human\n", commit[:12])
	}
	return nil
}
