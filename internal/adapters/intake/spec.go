// Package intake turns the open issues of a forge into task files in a queue directory.
// The rules every intake adapter follows are here (what an issue body must hold, what is
// written, what is withdrawn); github.go, gitlab.go and asana.go only list the issues.
package intake

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

// sp is Python's \s for str patterns (str.isspace); Go's \s is ASCII only. A body that
// uses a no-break space must read the same here as it did in the Python adapter.
const sp = `\t\n\v\f\r \x{1c}-\x{1f}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// wordEnd is Python's \b after a letter: the end of the text or a character that is not \w.
const wordEnd = `(?:$|[^\p{L}\p{N}_])`

var (
	taskIDRe          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	headingRe         = regexp.MustCompile(`^[` + sp + `]{0,3}#{1,6}[` + sp + `]+(.*?)[` + sp + `]*#*[` + sp + `]*$`)
	plainHeadingRe    = regexp.MustCompile(`(?i)^[` + sp + `]{0,3}(acceptance criteria):?[` + sp + `]*$`)
	criteriaHeadingRe = regexp.MustCompile(`(?i)^acceptance criteria` + wordEnd)
	openHeadingRe     = regexp.MustCompile(`(?i)^open questions?` + wordEnd)
	openLineRe        = regexp.MustCompile(`(?i)^[` + sp + `_*]*open questions?[` + sp + `]*:(.*)$`)
	itemRe            = regexp.MustCompile(`^[` + sp + `]*[-*][` + sp + `]+(?:\[[ xX]\][` + sp + `]+)?(.+?)[` + sp + `]*$`)
	labelledRe        = regexp.MustCompile(`(?i)^[` + sp + `]*(touches|depends[ _-]?on)[` + sp + `]*:[` + sp + `]*(.*?)[` + sp + `]*$`)
	listSplitRe       = regexp.MustCompile(`[,` + sp + `]+`)
	urlRe             = regexp.MustCompile(`^https?://[^` + sp + `]+$`)
)

const (
	maxCriteria  = 10
	warnCriteria = 7
	maxText      = 1000
	perPage      = 100
	maxPages     = 20
	standard     = "docs/spec-standard.md"
)

// Fields are what an issue body can state: the criteria, the paths it touches and, when
// the body has a `Depends on:` line, the task ids it waits for (nil when it has none).
type Fields struct {
	Criteria  []string
	Touches   []string
	DependsOn []string
}

func pyIsSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

func pyStrip(s string) string { return strings.TrimFunc(s, pyIsSpace) }

// pyFields is Python's str.split() with no argument.
func pyFields(s string) []string { return strings.FieldsFunc(s, pyIsSpace) }

// cutRunes is Python's s[:n].
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// pyList is Python's repr() of a list of strings.
func pyList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = common.PyRepr(item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func isNone(text string) bool {
	switch strings.ToLower(strings.Trim(text, " \t_*.")) {
	case "", "none":
		return true
	}
	return false
}

func worktreePath(path string) bool {
	if filepath.IsAbs(path) {
		return false
	}
	first, _, _ := strings.Cut(filepath.Clean(path), "/")
	return first != ".." && first != "." && first != ".git"
}

// isIssueNumber is Python's re.fullmatch(r"#\d+", s); \d is any decimal digit.
func isIssueNumber(s string) bool {
	if len(s) < 2 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// SpecCheck is the fields, refusals and warnings for an issue body, by the rules in
// docs/spec-standard.md that the body alone can show. The fields are nil when there is a
// refusal. dependsText is false on a forge with native dependencies, where a `Depends on:`
// line is refused so the order lives in one place.
func SpecCheck(body, idPrefix string, dependsText bool) (*Fields, []string, []string) {
	if strings.Contains(body, "<!--") {
		return nil, []string{"the body contains an HTML comment, so intake cannot be sure what the page shows"}, nil
	}
	var criteria, openQuestions []string
	section, seen := "", false
	labelled := map[string][]string{}
	body = strings.ReplaceAll(strings.ReplaceAll(body, "\r\n", "\n"), "\r", "\n")
	for line := range strings.SplitSeq(body, "\n") {
		heading := headingRe.FindStringSubmatch(line)
		if heading == nil {
			heading = plainHeadingRe.FindStringSubmatch(line)
		}
		if heading != nil {
			title := heading[1]
			switch {
			case !seen && criteriaHeadingRe.MatchString(title):
				section, seen = "criteria", true
			case openHeadingRe.MatchString(title):
				section = "open"
			default:
				section = ""
			}
			continue
		}
		item := itemRe.FindStringSubmatch(line)
		if section == "criteria" && item != nil {
			criteria = append(criteria, item[1])
			continue
		}
		if marker := openLineRe.FindStringSubmatch(line); marker != nil {
			if !isNone(marker[1]) {
				openQuestions = append(openQuestions, pyStrip(line))
			}
			continue
		}
		if section == "open" && !isNone(line) {
			openQuestions = append(openQuestions, pyStrip(line))
			continue
		}
		if label := labelledRe.FindStringSubmatch(line); label != nil {
			key := "depends_on"
			if strings.ToLower(label[1]) == "touches" {
				key = "touches"
			}
			values := labelled[key]
			if values == nil {
				values = []string{}
			}
			for _, v := range listSplitRe.Split(label[2], -1) {
				if v != "" {
					values = append(values, v)
				}
			}
			labelled[key] = values
		}
	}
	var refusals, warnings []string
	switch {
	case len(criteria) == 0:
		refusals = append(refusals, `no "Acceptance criteria" heading with a "- " list under it`)
	case len(criteria) > maxCriteria:
		refusals = append(refusals, fmt.Sprintf("%d acceptance criteria, more than %d: split it into sub-issues (%s)",
			len(criteria), maxCriteria, standard))
	case len(criteria) >= warnCriteria:
		warnings = append(warnings, fmt.Sprintf("%d acceptance criteria; consider a split (%s)", len(criteria), standard))
	}
	for _, c := range criteria {
		if len([]rune(c)) > maxText {
			refusals = append(refusals, fmt.Sprintf("an acceptance criterion is longer than %d characters", maxText))
			break
		}
	}
	if len(openQuestions) > 0 {
		refusals = append(refusals, fmt.Sprintf("open questions are left: %s; decide them and record the choice under Decisions",
			common.PyRepr(cutRunes(openQuestions[0], 200))))
	}
	fields := &Fields{Criteria: criteria}
	touches := labelled["touches"]
	var bad []string
	for _, t := range touches {
		if !worktreePath(t) {
			bad = append(bad, t)
		}
	}
	if len(bad) > 0 || len(touches) == 0 {
		got := "none"
		if len(bad) > 0 {
			got = pyList(bad)
		}
		refusals = append(refusals, "Touches must list relative paths inside the repo, got "+got)
	} else {
		set := map[string]bool{}
		for _, t := range touches {
			set[filepath.Clean(t)] = true
		}
		fields.Touches = sortedKeys(set)
	}
	depends, hasDepends := labelled["depends_on"]
	switch {
	case hasDepends && !dependsText:
		refusals = append(refusals, `a Depends on: line is refused here; use the forge's native "blocked by" relation instead`)
	case hasDepends:
		ids := make([]string, len(depends))
		var badIDs []string
		for i, d := range depends {
			ids[i] = d
			if isIssueNumber(d) {
				ids[i] = idPrefix + "-" + d[1:]
			}
			if !taskIDRe.MatchString(ids[i]) {
				badIDs = append(badIDs, ids[i])
			}
		}
		if len(badIDs) > 0 || len(ids) == 0 {
			got := "none"
			if len(badIDs) > 0 {
				got = pyList(badIDs)
			}
			refusals = append(refusals, "Depends on must be task ids or #numbers, got "+got)
		} else {
			set := map[string]bool{}
			for _, id := range ids {
				set[id] = true
			}
			fields.DependsOn = sortedKeys(set)
		}
	}
	if len(refusals) > 0 {
		return nil, refusals, warnings
	}
	return fields, refusals, warnings
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

type blocker struct {
	Repo   string
	Number int
	// State is open, completed or not_planned; a completed blocker has landed and adds no wait.
	State string
}

// issue is one normalised issue of any forge. SubIssues counts its children: a parent
// never runs, only its sub-issues do.
type issue struct {
	Number    int
	Title     string
	Body      string
	URL       string
	SubIssues int
	BlockedBy []blocker
	// Tags are the names of the issue's tags, for the adapters that have them (Asana).
	Tags []string
}

// relationRefusals is the depends_on ids and the refusals from an issue's native relations.
func relationRefusals(is issue, repo, idPrefix string) ([]string, []string) {
	var refusals []string
	ids := map[string]bool{}
	if is.SubIssues != 0 {
		advice := "so remove its label and label the sub-issues"
		if idPrefix == "as" {
			// Asana intake reaches sub-tasks only through a tagged parent, so the parent keeps its tag.
			advice = "only its tagged sub-tasks run; keep the parent's tag, intake finds them through it"
		}
		refusals = append(refusals, fmt.Sprintf("it has %d sub-issue(s); a parent never runs, %s", is.SubIssues, advice))
	}
	for _, b := range is.BlockedBy {
		name := fmt.Sprintf("%s#%d", b.Repo, b.Number)
		switch {
		case strings.ToLower(b.Repo) != strings.ToLower(repo):
			refusals = append(refusals, fmt.Sprintf("it is blocked by %s in another repository, which the queue cannot see", name))
		case b.State == "open":
			ids[fmt.Sprintf("%s-%d", idPrefix, b.Number)] = true
		case b.State != "completed":
			refusals = append(refusals, fmt.Sprintf("it is blocked by %s, which was closed without landing", name))
		}
	}
	return sortedKeys(ids), refusals
}

// issueToTask is the task, or the problem that stops it, for one normalised issue, with the
// warnings found on the way. products are the products the profile declares: for an Asana
// task, when there are any, the task's `product` comes from its tags (see productFromTags).
func issueToTask(is issue, adapter, repo, idPrefix string, dependsText bool, products []string) (taskID string, task map[string]any, problem string, warnings []string) {
	taskID = fmt.Sprintf("%s-%d", idPrefix, is.Number)
	fields, refusals, warnings := SpecCheck(is.Body, idPrefix, dependsText)
	native, more := relationRefusals(is, repo, idPrefix)
	refusals = append(refusals, more...)
	title := cutRunes(strings.Join(pyFields(is.Title), " "), 200)
	if title == "" {
		refusals = append(refusals, "the issue has no title")
	}
	product := ""
	if adapter == "asana-tasks" && len(products) > 0 {
		var reason string
		if product, reason = productFromTags(is.Tags, products); reason != "" {
			refusals = append(refusals, reason)
		}
	}
	depends := map[string]bool{}
	if fields != nil {
		for _, d := range fields.DependsOn {
			depends[d] = true
		}
	}
	for _, d := range native {
		depends[d] = true
	}
	if depends[taskID] {
		refusals = append(refusals, "the issue depends on itself")
	}
	if len(refusals) > 0 {
		return taskID, nil, strings.Join(refusals, "; "), warnings
	}
	source := map[string]any{"adapter": adapter, "ref": fmt.Sprintf("%s#%d", repo, is.Number)}
	if urlRe.MatchString(is.URL) {
		source["url"] = is.URL
	}
	task = map[string]any{
		"id":                  taskID,
		"title":               title,
		"acceptance_criteria": fields.Criteria,
		"source":              source,
		"touches":             fields.Touches,
	}
	if product != "" {
		task["product"] = product
	}
	if len(depends) > 0 {
		task["depends_on"] = sortedKeys(depends)
	}
	return taskID, task, "", warnings
}
