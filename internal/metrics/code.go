package metrics

import (
	"regexp"
	"sort"
	"strconv"
	"time"
)

// Code metric names. docs/metrics.md defines each.
const (
	CodeMutationScore    = "code.mutation_score"
	CodeSurvivingMutants = "code.surviving_mutants"
	CodeLintFindings     = "code.lint_findings"
	CodeReviewRounds     = "code.review_change_rounds"
	CodeRepairLoops      = "code.repair_loops"
	CodeFilesTouched     = "code.files_touched"
	CodeFileChurn        = "code.file_churn"
	CodeEscapedDefects   = "code.escaped_defects"
)

// MaxTouchedFiles caps the file list a files_touched sample keeps.
const MaxTouchedFiles = 400

var mutantsLine = regexp.MustCompile(`(\d+) mutants killed, (\d+) survived`)

// CodeSamples measures the code a conversation produced, from its role reports and events. File churn needs
// the other conversations of the project and is added by the recorder.
func CodeSamples(snap Snapshot) []Sample {
	var last time.Time
	for _, e := range snap.Events {
		last = e.Time()
	}
	built := len(snap.Reports) > 0
	base := Sample{Scope: ScopeCode, Project: snap.Project, Conversation: snap.Conversation, At: last, Source: "reports"}
	mk := func(metric, unit string, v float64, dims map[string]any) Sample {
		s := base
		s.Key, s.Metric, s.Unit, s.Value, s.Dims = "c:"+snap.Conversation+":"+metric, metric, unit, v, dims
		return s
	}
	var out []Sample

	killed, survived := map[string]int{}, map[string]int{}
	lint, reviews, reviewed := 0, 0, false
	for _, r := range snap.Reports {
		switch r.Role {
		case "qc":
			for _, c := range r.Checks {
				if c.Name != "mutation" {
					continue
				}
				if m := mutantsLine.FindStringSubmatch(c.Detail); m != nil { // the latest QC run of a lane replaces the earlier
					killed[r.Lane], _ = strconv.Atoi(m[1])
					survived[r.Lane], _ = strconv.Atoi(m[2])
				}
			}
			for _, f := range r.Findings {
				if f.Rule == "qc-lint" {
					lint++
				}
			}
		case "code-review":
			reviewed = true
			if r.Verdict == "fail" {
				reviews++
			}
		}
	}
	k, s := 0, 0
	for lane := range killed {
		k += killed[lane]
		s += survived[lane]
	}
	if k+s > 0 {
		out = append(out,
			mk(CodeMutationScore, "ratio", float64(k)/float64(k+s), map[string]any{"killed": k, "survived": s}),
			mk(CodeSurvivingMutants, "count", float64(s), nil))
	}
	if built {
		out = append(out, mk(CodeLintFindings, "count", float64(lint), nil))
	}
	if reviewed {
		out = append(out, mk(CodeReviewRounds, "count", float64(reviews), nil))
	}

	loops, byKind := 0, map[string]any{}
	bugs := 0
	touched := map[string]bool{}
	for _, e := range snap.Events {
		switch e.Type {
		case EvSendBack:
			loops++
			kind := str(e.Detail["kind"])
			byKind[kind] = int(num(byKind[kind])) + 1
		case EvBugReported:
			bugs++
		case EvStepDone:
			if files, ok := e.Detail["files"].([]any); ok {
				for _, f := range files {
					if name := str(f); name != "" {
						touched[name] = true
					}
				}
			}
		}
	}
	if built || loops > 0 {
		out = append(out, mk(CodeRepairLoops, "count", float64(loops), byKind))
	}
	if built {
		out = append(out, mk(CodeEscapedDefects, "count", float64(bugs), nil))
	}
	if len(touched) > 0 {
		names := make([]string, 0, len(touched))
		for f := range touched {
			names = append(names, f)
		}
		sort.Strings(names)
		if len(names) > MaxTouchedFiles {
			names = names[:MaxTouchedFiles]
		}
		out = append(out, mk(CodeFilesTouched, "count", float64(len(touched)), map[string]any{"files": names}))
	}
	return out
}

// touchedFiles is the file list of a files_touched sample.
func touchedFiles(samples []Sample) (Sample, []string, bool) {
	for _, s := range samples {
		if s.Metric != CodeFilesTouched {
			continue
		}
		var files []string
		if list, ok := s.Dims["files"].([]string); ok {
			files = list
		}
		return s, files, len(files) > 0
	}
	return Sample{}, nil, false
}
