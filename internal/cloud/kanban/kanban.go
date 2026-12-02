package kanban

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/cloud/decisions"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/issuelink"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/strategist"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	StatusBacklog    = "status:backlog"
	StatusInProgress = "status:in-progress"
	StatusInQC       = "status:in-qc"
	StatusInReview   = "status:in-review"
	StatusBlocked    = "status:blocked"
	StatusDone       = "status:done"

	EvLaneIssueSynced = issuelink.EvLaneIssueSynced
	EvLanePROpened    = "lane-pr-opened"
	EvLanePRMerged    = "lane-pr-merged"

	// LabelFactory marks every issue the factory opens, so the project board can tell factory work from a person's own
	// issues. LabelReady is what a person adds to an issue to hand it to the factory; the factory removes it once collected.
	// internal/board keeps its own copies of these literals (it must not import internal/cloud).
	LabelFactory = "t12:factory"
	LabelReady   = "t12:ready"

	IssueTemplatePath = ".t12/issue-template.md"
)

const DefaultIssueTemplate = `### User Story / Scope
{{story}}

### Acceptance Criteria
{{acceptance_criteria}}

### Delivery Context
- **Sprint Checkpoint:** {{sprint}}
- **Lane:** ` + "`{{lane}}`" + `
- **Request:** ` + "`{{request_id}}`" + `
{{plan_ref}}{{depends_on}}{{notes}}`

// LoadIssueTemplate reads a repo-specific BA/PM issue template from .t12/issue-template.md when present.
func LoadIssueTemplate(prodDir string) string {
	if strings.TrimSpace(prodDir) != "" {
		raw, err := os.ReadFile(filepath.Join(prodDir, IssueTemplatePath))
		if err == nil {
			if trimmed := strings.TrimSpace(string(raw)); trimmed != "" {
				return trimmed
			}
		}
	}
	return DefaultIssueTemplate
}

// SprintMilestoneTitle formats a GitHub Milestone name for a 1-indexed sprint wave.
func SprintMilestoneTitle(sprint int) string {
	return fmt.Sprintf("Sprint %d", max(sprint, 1))
}

// RenderTaskIssue renders a GitHub Issue title and BA/PM body for a factory task lane.
func RenderTaskIssue(tmpl, reqID string, task strategist.Task, change *spec.Change, planNumber int) (title, body string) {
	if strings.TrimSpace(tmpl) == "" {
		tmpl = DefaultIssueTemplate
	}
	title = strings.TrimSpace(task.Title)
	prefix := "[" + task.ID + "]"
	if title == "" {
		title = prefix + " " + strings.Join(task.Capabilities, ", ")
	} else if !strings.HasPrefix(title, prefix) {
		title = prefix + " " + title
	}

	story, checklist := renderAcceptance(task, change, false)
	planRef := ""
	if planNumber > 0 {
		planRef = fmt.Sprintf("- **Plan Issue:** #%d\n", planNumber)
	}
	depsLine := ""
	if len(task.DependsOn) > 0 {
		depsLine = fmt.Sprintf("- **Depends On:** `%s`\n", strings.Join(task.DependsOn, "`, `"))
	}
	notesLine := ""
	if n := strings.TrimSpace(task.Notes); n != "" {
		notesLine = fmt.Sprintf("\n### Engineering Notes\n%s\n", n)
	}

	repl := strings.NewReplacer(
		"{{title}}", title,
		"{{story}}", story,
		"{{acceptance_criteria}}", checklist,
		"{{sprint}}", SprintMilestoneTitle(task.Sprint),
		"{{lane}}", task.ID,
		"{{request_id}}", reqID,
		"{{plan_ref}}", planRef,
		"{{depends_on}}", depsLine,
		"{{notes}}", notesLine,
	)
	body = strings.TrimSpace(repl.Replace(tmpl))
	marker := LaneMarker(reqID, task.ID)
	if !strings.Contains(body, marker) {
		body += "\n\n" + marker
	}
	return title, body
}

// LaneMarker is the hidden marker that ends a lane issue body; it ties the issue to its request and lane.
func LaneMarker(reqID, lane string) string {
	return fmt.Sprintf("<!-- t12-kanban request:%s lane:%s -->", reqID, lane)
}

// RequestMarker is the hidden marker that ties a plan or feature issue to its request.
func RequestMarker(reqID string) string {
	return fmt.Sprintf("<!-- t12-kanban request:%s -->", reqID)
}

// EnsureRequestMarker appends the request marker to body unless the body already carries a t12-kanban marker for reqID.
func EnsureRequestMarker(body, reqID string) string {
	if strings.Contains(body, "<!-- t12-kanban request:"+reqID) {
		return body
	}
	return strings.TrimRight(body, "\n ") + "\n\n" + RequestMarker(reqID)
}

// FindLaneIssue finds the issue whose body carries the lane marker, so a lane whose issue event was lost is not opened twice.
func FindLaneIssue(issues []ghapi.BoardIssue, reqID, lane string) (ghapi.BoardIssue, bool) {
	marker := LaneMarker(reqID, lane)
	for _, iss := range issues {
		if strings.Contains(iss.Body, marker) {
			return iss, true
		}
	}
	return ghapi.BoardIssue{}, false
}

// OwnsIssue reports whether an issue body ties the issue to the conversation: a lane, plan or feature marker, or the
// metadata of a need-decision issue.
func OwnsIssue(body, reqID string) bool {
	if reqID == "" {
		return false
	}
	if strings.Contains(body, "<!-- t12-kanban request:"+reqID) {
		return true
	}
	meta, ok := decisions.ParseMetadata(body)
	return ok && meta.RequestID == reqID
}

func renderAcceptance(task strategist.Task, change *spec.Change, checked bool) (story, checklist string) {
	box := "[ ]"
	if checked {
		box = "[x]"
	}
	var stories []string
	var lines []string
	critSet := map[string]bool{}
	for _, cid := range task.Criteria {
		critSet[cid] = true
	}

	if change != nil {
		for _, cp := range change.Capabilities {
			if len(task.Capabilities) > 0 && !slices.Contains(task.Capabilities, cp.Name) {
				continue
			}
			if s := strings.TrimSpace(cp.Story); s != "" {
				stories = append(stories, s)
			}
			for _, rq := range cp.Requirements {
				includeReq := len(critSet) == 0 || critSet[rq.ID]
				if !includeReq {
					for _, sc := range rq.Scenarios {
						if critSet[sc.ID] {
							includeReq = true
							break
						}
					}
				}
				if !includeReq {
					continue
				}
				lines = append(lines, fmt.Sprintf("- %s **%s %s**: %s", box, rq.ID, rq.Title, rq.Text))
				for _, sc := range rq.Scenarios {
					if len(critSet) == 0 || critSet[sc.ID] || critSet[rq.ID] {
						lines = append(lines, fmt.Sprintf("  - %s `%s` %s", box, sc.ID, sc.Name))
					}
				}
			}
		}
	}

	if len(stories) == 0 {
		story = cmp.Or(strings.TrimSpace(task.Title), "Deliver "+strings.Join(task.Capabilities, ", "))
	} else {
		story = strings.Join(stories, "\n\n")
	}
	if len(lines) == 0 {
		if len(task.Criteria) > 0 {
			for _, c := range task.Criteria {
				lines = append(lines, fmt.Sprintf("- %s `%s`", box, c))
			}
		} else {
			lines = append(lines, fmt.Sprintf("- %s Complete `%s` verification and merge into staging", box, task.ID))
		}
	}
	return story, strings.Join(lines, "\n")
}

// DeriveLaneStatus maps a lane's append-only events to a GitHub Kanban status label.
func DeriveLaneStatus(lane string, events []record.Event) string {
	status := StatusBacklog
	for _, ev := range events {
		if ev.Lane != lane {
			continue
		}
		switch ev.Type {
		case orchestrator.EvTaskAdded:
			status = StatusBacklog
		case record.EvStepStarted:
			switch ev.Step {
			case orchestrator.QC, orchestrator.UICheck, orchestrator.QA:
				status = StatusInQC
			case orchestrator.CodeReview, orchestrator.Policy, orchestrator.RedTeam, orchestrator.Deslop:
				status = StatusInReview
			default:
				status = StatusInProgress
			}
		case record.EvQuestion, record.EvProblem, record.EvRequestBlocked, orchestrator.EvParked:
			status = StatusBlocked
		case record.EvAnswer:
			status = StatusInProgress
		case record.EvMerged, record.EvLaneDone:
			status = StatusDone
		}
	}
	return status
}

// MergeLabels preserves non-status labels while replacing any prior status:* label.
func MergeLabels(existing []string, taskType, status string) []string {
	out := make([]string, 0, len(existing)+2)
	add := func(label string) {
		label = strings.TrimSpace(label)
		if label != "" && !slices.Contains(out, label) {
			out = append(out, label)
		}
	}
	for _, lb := range existing {
		lb = strings.TrimSpace(lb)
		if lb == "" || strings.HasPrefix(lb, "status:") {
			continue
		}
		add(lb)
	}
	add(LabelFactory)
	if taskType != "" {
		add(taskType)
	}
	add(status)
	return out
}

// RenderLanePR builds a tracked Pull Request title and Markdown body for a task lane.
func RenderLanePR(reqID string, task strategist.Task, change *spec.Change, issueNumber int, reports []record.RoleReport, merged bool) (title, body string) {
	title = strings.TrimSpace(task.Title)
	prefix := "[" + task.ID + "]"
	if title == "" {
		title = prefix + " " + strings.Join(task.Capabilities, ", ")
	} else if !strings.HasPrefix(title, prefix) {
		title = prefix + " " + title
	}

	var b strings.Builder
	if issueNumber > 0 {
		fmt.Fprintf(&b, "Closes #%d\n\n", issueNumber)
	}
	fmt.Fprintf(&b, "- **Sprint Checkpoint:** %s\n", SprintMilestoneTitle(task.Sprint))
	fmt.Fprintf(&b, "- **Request:** `%s`\n", reqID)
	fmt.Fprintf(&b, "- **Lane:** `%s`\n\n", task.ID)

	_, checklist := renderAcceptance(task, change, merged)
	b.WriteString("### Acceptance Criteria\n")
	b.WriteString(checklist)
	b.WriteString("\n\n### Quality & Review Verification\n")

	latest := map[string]record.RoleReport{}
	for _, rep := range reports {
		if rep.Lane != task.ID {
			continue
		}
		key := cmp.Or(rep.Step, rep.Role)
		latest[key] = rep
	}
	trackedSteps := []string{orchestrator.QC, orchestrator.UICheck, orchestrator.CodeReview, orchestrator.Policy}
	var wroteRow bool
	for _, step := range trackedSteps {
		rep, ok := latest[step]
		if !ok {
			continue
		}
		if !wroteRow {
			b.WriteString("| Check | Verdict | Findings |\n| --- | --- | --- |\n")
			wroteRow = true
		}
		fmt.Fprintf(&b, "| `%s` | %s | %d |\n", step, cmp.Or(string(rep.Verdict), "pending"), len(rep.Findings))
	}
	if !wroteRow {
		b.WriteString("_Awaiting QC and code review results._\n")
	}
	return title, strings.TrimSpace(b.String())
}

type SprintProgress struct {
	Name       string
	Total      int
	Done       int
	InProgress int
	InQC       int
	InReview   int
	Blocked    int
	Backlog    int
}

type ProgressReport struct {
	Repository string
	TotalTasks int
	Done       int
	InProgress int
	InQC       int
	InReview   int
	Blocked    int
	Backlog    int
	MergedPRs  int
	OpenPRs    int
	Sprints    []SprintProgress
	Blockers   []ghapi.BoardIssue
	RecentPRs  []ghapi.PullRequest
}

// BuildProgressReport aggregates GitHub Kanban issues and PRs into sprint and status metrics.
func BuildProgressReport(repoSlug string, issues []ghapi.BoardIssue, prs []ghapi.PullRequest) ProgressReport {
	r := ProgressReport{Repository: repoSlug}
	bySprint := map[string]*SprintProgress{}
	sprintOrder := func(name string) int {
		if name == "" {
			return 999999
		}
		if rest, ok := strings.CutPrefix(strings.ToLower(name), "sprint "); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil {
				return n
			}
		}
		return 999998
	}

	for _, iss := range issues {
		if hasLabel(iss.Labels, "plan") || hasLabel(iss.Labels, "need-decision") {
			if strings.EqualFold(iss.State, "open") && hasLabel(iss.Labels, "need-decision") {
				r.Blockers = append(r.Blockers, iss)
			}
			continue
		}
		r.TotalTasks++
		ms := cmp.Or(strings.TrimSpace(iss.Milestone), "Unscheduled")
		sp := bySprint[ms]
		if sp == nil {
			sp = &SprintProgress{Name: ms}
			bySprint[ms] = sp
		}
		sp.Total++

		status := boardIssueStatus(iss)
		switch status {
		case StatusDone:
			r.Done++
			sp.Done++
		case StatusInProgress:
			r.InProgress++
			sp.InProgress++
		case StatusInQC:
			r.InQC++
			sp.InQC++
		case StatusInReview:
			r.InReview++
			sp.InReview++
		case StatusBlocked:
			r.Blocked++
			sp.Blocked++
			r.Blockers = append(r.Blockers, iss)
		default:
			r.Backlog++
			sp.Backlog++
		}
	}

	for _, pr := range prs {
		if pr.Merged {
			r.MergedPRs++
		} else if strings.EqualFold(pr.State, "open") {
			r.OpenPRs++
		}
		r.RecentPRs = append(r.RecentPRs, pr)
	}
	sort.SliceStable(r.RecentPRs, func(i, j int) bool {
		return r.RecentPRs[i].Number > r.RecentPRs[j].Number
	})
	if len(r.RecentPRs) > 10 {
		r.RecentPRs = r.RecentPRs[:10]
	}

	for _, sp := range bySprint {
		r.Sprints = append(r.Sprints, *sp)
	}
	sort.Slice(r.Sprints, func(i, j int) bool {
		oi, oj := sprintOrder(r.Sprints[i].Name), sprintOrder(r.Sprints[j].Name)
		if oi != oj {
			return oi < oj
		}
		return r.Sprints[i].Name < r.Sprints[j].Name
	})
	return r
}

func boardIssueStatus(iss ghapi.BoardIssue) string {
	if strings.EqualFold(iss.State, "closed") {
		return StatusDone
	}
	for _, lb := range iss.Labels {
		switch lb {
		case StatusDone, StatusInProgress, StatusInQC, StatusInReview, StatusBlocked, StatusBacklog:
			return lb
		}
	}
	return StatusBacklog
}

func hasLabel(labels []string, target string) bool {
	for _, lb := range labels {
		if strings.EqualFold(lb, target) {
			return true
		}
	}
	return false
}

// RenderMarkdown formats the GitHub progress report as concise Markdown.
func (r ProgressReport) RenderMarkdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# GitHub Progress Report: %s\n\n", cmp.Or(r.Repository, "repository"))
	fmt.Fprintf(&b, "| Tasks Total | Done | In Progress | In QC | In Review | Blocked | Backlog | PRs Merged | Open PRs |\n")
	fmt.Fprintf(&b, "| --- | --- | --- | --- | --- | --- | --- | --- | --- |\n")
	fmt.Fprintf(&b, "| %d | %d | %d | %d | %d | %d | %d | %d | %d |\n",
		r.TotalTasks, r.Done, r.InProgress, r.InQC, r.InReview, r.Blocked, r.Backlog, r.MergedPRs, r.OpenPRs)

	if len(r.Sprints) > 0 {
		b.WriteString("\n## Sprint Checkpoints\n")
		b.WriteString("| Sprint | Done / Total | In Progress | In QC | In Review | Blocked | Backlog |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n")
		for _, sp := range r.Sprints {
			fmt.Fprintf(&b, "| %s | %d / %d | %d | %d | %d | %d | %d |\n",
				sp.Name, sp.Done, sp.Total, sp.InProgress, sp.InQC, sp.InReview, sp.Blocked, sp.Backlog)
		}
	}
	if len(r.Blockers) > 0 {
		b.WriteString("\n## Open Blockers & Decisions\n")
		for _, iss := range r.Blockers {
			fmt.Fprintf(&b, "- #%d %s (%s)\n", iss.Number, iss.Title, cmp.Or(iss.URL, iss.Ref))
		}
	}
	if len(r.RecentPRs) > 0 {
		b.WriteString("\n## Pull Requests\n")
		for _, pr := range r.RecentPRs {
			state := pr.State
			if pr.Merged {
				state = "merged"
			} else if pr.Draft {
				state = "draft"
			}
			fmt.Fprintf(&b, "- PR #%d [%s] %s (`%s` -> `%s`)\n", pr.Number, state, pr.Title, pr.Head, pr.Base)
		}
	}
	return strings.TrimSpace(b.String()) + "\n"
}
