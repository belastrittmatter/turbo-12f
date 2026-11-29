package model

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/limits"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const DefaultMaxLanes = 3

// DefaultReviews are the review roles every candidate needs an approval from: one for bugs and
// security, one for code quality.
var DefaultReviews = []string{"reviewer-bugs", "reviewer-quality"}

// GatesRenamed is the refusal for a profile or task that still declares `gates`.
var GatesRenamed = profile.GatesRenamed

// Phases a run moves through; the state machine is the only control flow.
var Phases = []string{"unadmitted", "ready", "tdd", "qc", "local-verified", "paused", "stopped"}

var forwardTransitions = map[string][]string{
	"unadmitted":     {"ready"},
	"ready":          {"tdd", "paused", "stopped"},
	"tdd":            {"qc", "paused", "stopped"},
	"qc":             {"local-verified", "paused", "stopped"},
	"local-verified": {},
	"paused":         {"ready", "tdd", "qc", "stopped"},
	"stopped":        {},
}

// Repair sources: what sent a run back into the tdd loop.
const (
	// RepairFromStatic is a static failure in a production file: green repairs it.
	RepairFromStatic = "static"
	// RepairFromStaticTest is a static failure in a test file: it goes back to red's tier-fix mode.
	RepairFromStaticTest = "static-test"
	// RepairFromVerification is a failed verification: green repairs it.
	RepairFromVerification = "verification"
	// RepairFromReview is a review that asked for changes: the analyzer answers it.
	RepairFromReview       = "review"
	RepairFromTierOverflow = "tier-overflow"
	// RepairFromMutation is a surviving mutant: the run goes back to red in mutant mode.
	RepairFromMutation = "mutation"
)

// Transitions are the phases a run may move to from each phase. A repair (a static or
// verification failure, a change request) sends qc back to tdd.
func Transitions(from string) []string {
	out := slices.Clone(forwardTransitions[from])
	if from == "qc" && !slices.Contains(out, "tdd") {
		out = append(out, "tdd")
	}
	return out
}

// Transition moves the run to another phase, or refuses a move the table does not allow.
func Transition(run Run, to string) error {
	from, _ := run["phase"].(string)
	if to == from {
		return nil
	}
	allowed := Transitions(from)
	if !slices.Contains(allowed, to) {
		slices.Sort(allowed)
		names := "['none']"
		if len(allowed) > 0 {
			quoted := make([]string, len(allowed))
			for i, a := range allowed {
				quoted[i] = "'" + a + "'"
			}
			names = "[" + strings.Join(quoted, ", ") + "]"
		}
		return fmt.Errorf("cannot move %s from %s to %s; allowed: %s", TaskID(run), from, to, names)
	}
	now := nowS()
	switch {
	case to == "paused":
		run["paused_at"] = now
	case from == "paused" && run["paused_at"] != nil:
		budgets := run["budgets"].(map[string]any)
		budgets["paused_s"] = number(budgets["paused_s"]) + (now - number(run["paused_at"]))
		run["paused_at"] = nil
	}
	run["phase"] = to
	return nil
}

// number reads a stored number, whether it was just set (float64) or loaded (json.Number).
func number(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	}
	return 0
}

func nowS() float64 { return float64(time.Now().UnixMicro()) / 1e6 }

func ArchiveDirName(taskID string, ts int64) string {
	return fmt.Sprintf("%s.superseded-%d", taskID, ts)
}

// ArchiveRun is supersession, not reset: the old run record, its lanes, its evidence and its event log move
// aside under a timestamped name, in one transaction, so a kill leaves either the old run or the archive and
// never a mix. Nothing is overwritten or deleted; the archived record keeps every SHA and evidence ref, and the
// archived log is the same chain (only its stream name changes: the lines and hashes are copied as they are).
func ArchiveRun(h record.Home, run Run) (string, error) {
	taskID := TaskID(run)
	if _, err := h.DB.QueryRow(ctx(), `SELECT 1 FROM runs WHERE id = $1`, taskID); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			return "", fmt.Errorf("no run for task %q in %s", taskID, h.Dir)
		}
		return "", err
	}
	base := ArchiveDirName(taskID, time.Now().Unix())
	// events is append-only; its trigger lets a transaction that sets t12.purge delete (db.PurgeEvents does the same).
	_, err := h.DB.Batch(ctx(),
		db.S(`SELECT set_config('t12.purge', 'on', true)`),
		db.S(`INSERT INTO events (stream, seq, prev_hash, hash, line, doc, created_at)
SELECT $2, seq, prev_hash, hash, line, doc, created_at FROM events WHERE stream = $1`, RunStream(taskID), RunStream(base)),
		db.S(`DELETE FROM events WHERE stream = $1`, RunStream(taskID)),
		db.S(`UPDATE files SET scope = $2 WHERE scope = $1 AND path = ANY($3::text[])`, RunScope(taskID), RunScope(base), db.TextArray(archivedEvidence(h, taskID, run))),
		db.S(`UPDATE lanes SET owner = $2 WHERE owner = $1`, taskID, base),
		db.S(`UPDATE runs SET id = $2 WHERE id = $1`, taskID, base))
	if err != nil {
		return "", fmt.Errorf("archive run %s: %w", taskID, err)
	}
	return base, nil
}

// archivedEvidence is the evidence files (names under the run's scope) that the run record and its event log refer
// to. Only those move with the archive: `prepare` writes the new run's first outputs under the same scope before it
// archives the old run, and they must stay where they are.
func archivedEvidence(h record.Home, taskID string, run Run) []string {
	prefix := "evidence/" + taskID + "/"
	rels := map[string]bool{}
	collectEvidenceRefs(run, prefix, rels)
	if events, err := ReadEvents(h, taskID); err == nil {
		for _, event := range events {
			collectEvidenceRefs(event, prefix, rels)
		}
	}
	out := make([]string, 0, len(rels))
	for rel := range rels {
		out = append(out, rel)
	}
	slices.Sort(out)
	return out
}

// collectEvidenceRefs adds the name, relative to the run's evidence scope, of every evidence ref (a map with a path
// under prefix and a sha256) found anywhere in v.
func collectEvidenceRefs(v any, prefix string, into map[string]bool) {
	switch t := v.(type) {
	case map[string]any:
		if p, ok := t["path"].(string); ok && t["sha256"] != nil {
			if rel, found := strings.CutPrefix(p, prefix); found && filepath.IsLocal(rel) {
				into[rel] = true
			}
		}
		for _, child := range t {
			collectEvidenceRefs(child, prefix, into)
		}
	case []any:
		for _, child := range t {
			collectEvidenceRefs(child, prefix, into)
		}
	}
}

func LaneBranch(taskID, unit string) string { return "t12/" + taskID + "/" + unit }

func LaneWorktree(home, taskID, unit string) string {
	return filepath.Join(home, "worktrees", taskID+"@"+unit)
}

// VerifyCheckoutDir is where a task's detached checkouts for verification live.
func VerifyCheckoutDir(home, taskID string) string {
	return filepath.Join(home, "verify", taskID)
}

func quote(v any) string { return profile.Repr(v) }

// StaticKeys are the keys of a static check entry.
var staticKeys = []string{"name", "command"}

// CheckStatic is the admission check of one static entry: a name, a real argv, no bypass flag, and
// no other key. A `gates` list, the old name, is refused with the new one.
func CheckStatic(entry map[string]any) error {
	command, ok := entry["command"].([]any)
	if ok && len(command) > 0 {
		for _, part := range command {
			if _, isString := part.(string); !isString {
				ok = false
			}
		}
	} else {
		ok = false
	}
	if !ok {
		return fmt.Errorf("static check %s must have a non-empty argv command", quote(entry["name"]))
	}
	if err := sandbox.CheckCommand(Strings(entry["command"])); err != nil {
		return fmt.Errorf("static check %s rejected at admission: %v", quote(entry["name"]), err)
	}
	var extra []string
	for key := range entry {
		if !slices.Contains(staticKeys, key) {
			extra = append(extra, key)
		}
	}
	if len(extra) > 0 {
		slices.Sort(extra)
		quoted := make([]string, len(extra))
		for i, e := range extra {
			quoted[i] = "'" + e + "'"
		}
		return fmt.Errorf("static check %s: unknown keys [%s]; a static check takes only name and command",
			quote(entry["name"]), strings.Join(quoted, ", "))
	}
	return nil
}

// Strings reads a JSON list of strings; anything else is nil.
func Strings(v any) []string {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, e := range list {
		s, ok := e.(string)
		if !ok {
			return nil
		}
		out = append(out, s)
	}
	return out
}

func toInt(v any) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return int(i), err == nil
}

var (
	sourceWordRe = regexp.MustCompile(`^\S+$`)
	sourceURLRe  = regexp.MustCompile(`^https?://\S+$`)
)

func source(task map[string]any) (any, error) {
	raw, present := task["source"]
	if !present || raw == nil {
		return nil, nil
	}
	fail := func() (any, error) {
		return nil, fmt.Errorf(`source must be {"adapter": str, "ref": str, "url": http(s) URL (optional)}, each without whitespace: %s`, quote(raw))
	}
	src, ok := raw.(map[string]any)
	if !ok {
		return fail()
	}
	for key := range src {
		if key != "adapter" && key != "ref" && key != "url" {
			return fail()
		}
	}
	for _, key := range []string{"adapter", "ref"} {
		if s, ok := src[key].(string); !ok || !sourceWordRe.MatchString(s) {
			return fail()
		}
	}
	var url any
	if u, present := src["url"]; present && u != nil {
		if s, ok := u.(string); !ok || !sourceURLRe.MatchString(s) {
			return fail()
		}
		url = u
	}
	return map[string]any{"adapter": src["adapter"], "ref": src["ref"], "url": url}, nil
}

func pathsOverlap(a, b string) bool {
	sep := string(filepath.Separator)
	return a == b || strings.HasPrefix(a, b+sep) || strings.HasPrefix(b, a+sep)
}

// NewRunOptions are what `prepare` knows about the state home and the host.
type NewRunOptions struct {
	Supersedes string
	// Defaults are the state home's calibrated defaults; nil means the built-ins.
	Defaults       *limits.Calibrated
	DefaultsSource string
	SandboxAdapter string
	SandboxImage   string
}

// NewRun is the run record `prepare` creates, from the merged task (see profile.Apply).
func NewRun(task map[string]any, repo, home, baseCommit string, roles map[string]profile.Role, opt NewRunOptions) (Run, error) {
	now := nowS()
	defaults := limits.Builtin
	if opt.Defaults != nil {
		defaults = opt.Defaults.Values
	}
	budgetSource := opt.DefaultsSource
	if budgetSource == "" {
		budgetSource = "builtin"
	}
	budget := map[string]int{}
	for _, key := range limits.Keys {
		if v, ok := task[key]; ok {
			n, isInt := toInt(v)
			if !isInt {
				return nil, fmt.Errorf("%s must be an integer: %s", key, quote(v))
			}
			budget[key] = n
			budgetSource = "task"
		} else {
			budget[key] = defaults[key]
		}
	}
	if _, old := task["gates"]; old {
		return nil, errors.New(GatesRenamed)
	}
	rawStatic, _ := task["static"].([]any)
	static := make([]any, 0, len(rawStatic))
	for _, g := range rawStatic {
		entry, _ := g.(map[string]any)
		if entry == nil {
			return nil, fmt.Errorf("static check %s must have a non-empty argv command", quote(nil))
		}
		if err := CheckStatic(entry); err != nil {
			return nil, err
		}
		static = append(static, map[string]any{"name": entry["name"], "command": Strings(entry["command"])})
	}
	if len(static) == 0 {
		return nil, fmt.Errorf("task must declare at least one static check")
	}
	criteria, _ := task["acceptance_criteria"].([]any)
	if len(criteria) == 0 {
		return nil, fmt.Errorf("task must declare at least one acceptance criterion")
	}
	required := slices.Clone(DefaultReviews)
	if v, ok := task["required_reviews"]; ok {
		required = Strings(v)
	}
	reviewers := profile.ReviewRoles(roles)
	if required == nil || slices.ContainsFunc(required, func(r string) bool { return !slices.Contains(reviewers, r) }) {
		return nil, fmt.Errorf("required_reviews must be a list of review roles %v: %s", reviewers, quote(task["required_reviews"]))
	}
	verifyDeps := []string{}
	if v, ok := task["verify_deps"]; ok {
		verifyDeps = Strings(v)
	}
	if verifyDeps == nil || slices.ContainsFunc(verifyDeps, func(d string) bool { return !profile.IsRelative(d) }) {
		return nil, fmt.Errorf("verify_deps must be a list of relative paths inside the worktree: %s", quote(task["verify_deps"]))
	}
	normalized := make([]string, len(verifyDeps))
	for i, d := range verifyDeps {
		normalized[i] = filepath.Clean(d)
	}
	for i, a := range normalized {
		for _, b := range normalized[i+1:] {
			if pathsOverlap(a, b) {
				return nil, fmt.Errorf("verify_deps entries overlap: '%s' and '%s'", a, b)
			}
		}
	}
	var touches any
	if v, ok := task["touches"]; ok && v != nil {
		list := Strings(v)
		if len(list) == 0 || slices.ContainsFunc(list, func(t string) bool { return !profile.IsRelative(t) }) {
			return nil, fmt.Errorf("touches must be a non-empty list of relative paths inside the worktree: %s", quote(v))
		}
		set := map[string]bool{}
		for _, t := range list {
			set[filepath.Clean(t)] = true
		}
		sorted := make([]string, 0, len(set))
		for t := range set {
			sorted = append(sorted, t)
		}
		slices.Sort(sorted)
		touches = sorted
	}
	dependsOn := []string{}
	if v, ok := task["depends_on"]; ok {
		dependsOn = Strings(v)
	}
	if dependsOn == nil || slices.ContainsFunc(dependsOn, func(d string) bool { return taskIDRe.FindString(d) == "" }) {
		return nil, fmt.Errorf("depends_on must be a list of task ids: %s", quote(task["depends_on"]))
	}
	src, err := source(task)
	if err != nil {
		return nil, err
	}
	id, _ := task["id"].(string)
	if err := CheckID("task", id); err != nil {
		return nil, err
	}
	title := id
	if t, ok := task["title"].(string); ok {
		title = t
	}
	base := "main"
	if b, ok := task["base"].(string); ok {
		base = b
	}
	branch := "task/" + id
	if b, ok := task["branch"].(string); ok && b != "" {
		branch = b
	}
	digest, err := store.Canonical(task)
	if err != nil {
		return nil, err
	}
	runID := make([]byte, 16)
	if _, err := rand.Read(runID); err != nil {
		return nil, err
	}
	requireProbes, _ := task["require_probes"].(bool)
	engineer := EngineerTDD
	if mode, _ := task["engineer"].(string); mode == EngineerDeep {
		engineer = EngineerDeep
	}
	var supersedes any
	if opt.Supersedes != "" {
		supersedes = opt.Supersedes
	}
	var adapter, image any
	if opt.SandboxAdapter != "" {
		adapter = opt.SandboxAdapter
	}
	if opt.SandboxImage != "" {
		image = opt.SandboxImage
	}
	return Run{
		"version":             Version,
		"task_id":             id,
		"run_id":              hex.EncodeToString(runID),
		"title":               title,
		"acceptance_criteria": criteria,
		"repo":                repo,
		"base":                base,
		"base_commit":         baseCommit,
		"touches":             touches,
		"project":             nil,
		"project_paths":       nil,
		"depends_on":          dependsOn,
		"source":              src,
		"branch":              branch,
		"worktree":            filepath.Join(home, "worktrees", id),
		"phase":               "unadmitted",
		"prior_phase":         nil,
		"supersedes":          supersedes,
		"created_at":          now,
		"config_digest":       store.SHA256(digest),
		"budgets": map[string]any{
			"time_limit_s": budget["time_limit_s"], "op_limit": budget["op_limit"],
			"repair_cap": budget["repair_cap"], "cycle_limit": budget["cycle_limit"],
			"attempt_limit": budget["attempt_limit"], "started_at": now, "ops_used": 0, "repairs_used": 0,
		},
		"budget_source":    budgetSource,
		"measurements":     nil,
		"static":           static,
		"tdd":              nil,
		"candidate":        nil,
		"qc":               nil,
		"stop_reason":      nil,
		"require_probes":   requireProbes,
		"probes":           []any{},
		"sandbox_adapter":  adapter,
		"sandbox_image":    image,
		"role_map":         roles,
		"engineer":         engineer,
		"roles":            map[string]any{},
		"reviews":          []any{},
		"required_reviews": required,
		"verify_deps":      normalized,
		"escalations":      []any{},
		"deliveries":       []any{},
		"github_repo":      task["github_repo"],
		"gitlab_project":   task["gitlab_project"],
		"bitbucket_repo":   task["bitbucket_repo"],
		"asana_task_gid":   task["asana_task_gid"],
	}, nil
}
