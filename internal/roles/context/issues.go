package rolecontext

import (
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func resolveStartTextAndTitle(clean string, opts Options, startIssues []ghissue.Issue) (openedTitle, turnText string) {
	turnText = clean
	openedTitle = clean
	switch {
	case opts.Issue != nil && len(opts.Issues) == 0:
		if strings.TrimSpace(opts.Issue.InputText) != "" {
			turnText = strings.TrimSpace(opts.Issue.InputText)
		} else if len(startIssues) > 0 {
			turnText = ghissue.FormatInputs(startIssues, clean)
		}
		if strings.TrimSpace(opts.Issue.Title) != "" {
			openedTitle = strings.TrimSpace(opts.Issue.Title)
		}
	case len(startIssues) == 1:
		turnText = ghissue.FormatInputs(startIssues, clean)
		if openedTitle == "" {
			openedTitle = cmp.Or(strings.TrimSpace(startIssues[0].Title), startIssues[0].Ref)
		}
	case len(startIssues) > 1:
		turnText = ghissue.FormatInputs(startIssues, clean)
		if openedTitle == "" {
			openedTitle = fmt.Sprintf("%s (+%d more)", cmp.Or(strings.TrimSpace(startIssues[0].Title), startIssues[0].Ref), len(startIssues)-1)
		}
	}
	return openedTitle, turnText
}

func existingIssueEvidencePaths(home record.Home, req string) (map[string]string, error) {
	events, err := home.Events(req)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, ev := range events {
		if ev.Type != record.EvEvidence {
			continue
		}
		name, _ := ev.Detail["name"].(string)
		ref, _ := ev.Detail["ref"].(map[string]any)
		path, _ := ref["path"].(string)
		if name != "" && path != "" {
			out[name] = path
		}
	}
	return out, nil
}

func recordStartIssueEvidence(home record.Home, req string, opts Options, startIssues []ghissue.Issue, legacySnap []byte, stamp string) ([]AttachedIssue, error) {
	var attached []AttachedIssue
	single := len(startIssues) == 1
	for idx, iss := range startIssues {
		var snap []byte
		var err error
		if single && idx == 0 && len(legacySnap) > 0 {
			snap = legacySnap
		} else if single && idx == 0 && opts.Issue != nil {
			snap = nil
		} else {
			if snap, err = iss.SnapshotJSON(); err != nil {
				return nil, err
			}
		}
		evPath := ""
		if len(snap) > 0 {
			evRef, eerr := home.Evidence(req, "", Role, issueEvidenceName(iss.Ref, single), snap)
			if eerr != nil {
				return nil, eerr
			}
			evPath = evRef.Path
		}
		attached = append(attached, toAttachedIssue(iss, 1, stamp, evPath))
	}
	if len(attached) > 1 {
		manifestBytes, merr := json.MarshalIndent(attached, "", "  ")
		if merr != nil {
			return nil, merr
		}
		if _, eerr := home.Evidence(req, "", Role, "github-issues.json", manifestBytes); eerr != nil {
			return nil, eerr
		}
	}
	return attached, nil
}

func resolveMaxIssues(optsMax int, repoDir string) int {
	if optsMax > 0 {
		return ghissue.MaxIssues(optsMax)
	}
	if repoDir != "" {
		if _, prefs, err := product.LoadRepo(repoDir); err == nil && prefs.MaxIssueInputs() > 0 {
			return ghissue.MaxIssues(prefs.MaxIssueInputs())
		}
	}
	return ghissue.MaxIssues(0)
}

func issueFromInput(in *IssueInput) ghissue.Issue {
	var iss ghissue.Issue
	if len(in.Snapshot) > 0 {
		_ = json.Unmarshal(in.Snapshot, &iss)
	}
	if iss.Ref == "" {
		iss.Ref = strings.TrimSpace(in.Ref)
	}
	if iss.URL == "" {
		iss.URL = strings.TrimSpace(in.URL)
	}
	if iss.Title == "" {
		iss.Title = strings.TrimSpace(in.Title)
	}
	if iss.State == "" {
		iss.State = strings.TrimSpace(in.State)
	}
	if iss.Author == "" {
		iss.Author = strings.TrimSpace(in.Author)
	}
	return iss
}

func normalizeStartIssues(opts Options, repoSlug string, maxAllowed int) ([]ghissue.Issue, []byte, error) {
	if len(opts.Issues) > 0 {
		list, err := ghissue.NormalizeIssues(opts.Issues, repoSlug, maxAllowed)
		return list, nil, err
	}
	if opts.Issue != nil {
		iss := issueFromInput(opts.Issue)
		if strings.TrimSpace(iss.Ref) == "" && strings.TrimSpace(iss.URL) == "" {
			return nil, nil, fmt.Errorf("issue input is missing a reference")
		}
		if parsed, err := ghissue.ParseRefInRepo(cmp.Or(iss.Ref, iss.URL), repoSlug); err == nil {
			iss.Ref = parsed.String()
			iss.Repo = parsed.Slug()
			iss.Number = parsed.Number
			if iss.URL == "" {
				iss.URL = parsed.HTMLURL()
			}
		} else if repoSlug != "" {
			return nil, nil, err
		}
		return []ghissue.Issue{iss}, opts.Issue.Snapshot, nil
	}
	return nil, nil, nil
}

func issueEvidenceName(ref string, singleAtStart bool) string {
	if singleAtStart {
		return "github-issue.json"
	}
	var b strings.Builder
	b.WriteString("github-issue-")
	for _, r := range ref {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	b.WriteString(".json")
	return b.String()
}

func toAttachedIssue(iss ghissue.Issue, turn int, addedAt, evPath string) AttachedIssue {
	return AttachedIssue{
		Ref:       iss.Ref,
		URL:       iss.URL,
		Title:     iss.Title,
		State:     iss.State,
		Author:    iss.Author,
		Labels:    slices.Clone(iss.Labels),
		Evidence:  evPath,
		AddedTurn: turn,
		AddedAt:   addedAt,
	}
}

func sourceEntries(issues []AttachedIssue) []map[string]any {
	out := make([]map[string]any, 0, len(issues))
	for _, iss := range issues {
		m := map[string]any{"ref": iss.Ref}
		if iss.URL != "" {
			m["url"] = iss.URL
		}
		if iss.Title != "" {
			m["title"] = iss.Title
		}
		if iss.State != "" {
			m["state"] = iss.State
		}
		if iss.Author != "" {
			m["author"] = iss.Author
		}
		if len(iss.Labels) > 0 {
			m["labels"] = iss.Labels
		}
		if iss.Evidence != "" {
			m["evidence"] = iss.Evidence
		}
		out = append(out, m)
	}
	return out
}

func buildIssuesUpdateText(addedIssues []ghissue.Issue, removedRefs []string, active []AttachedIssue, maxN int, note string) string {
	var b strings.Builder
	b.WriteString("Updated attached GitHub issues.\n")
	if len(addedIssues) > 0 {
		activeCount := max(len(active), len(addedIssues))
		updateBudget := (ghissue.MaxTotalBytes / activeCount) * len(addedIssues)
		b.WriteString("\n### Newly attached issues\n\n")
		b.WriteString(ghissue.FormatInputsWithBudget(addedIssues, "", updateBudget))
		b.WriteString("\n")
	}
	if len(removedRefs) > 0 {
		fmt.Fprintf(&b, "\nRemoved issues: %s\n", strings.Join(removedRefs, ", "))
	}
	if len(active) == 0 {
		fmt.Fprintf(&b, "\nActive GitHub issues: none (0 of %d).\n", maxN)
	} else {
		fmt.Fprintf(&b, "\nActive GitHub issues (%d of %d):\n", len(active), maxN)
		for _, a := range active {
			fmt.Fprintf(&b, "- %s: %s\n", a.Ref, cmp.Or(a.Title, a.URL))
		}
	}
	if n := strings.TrimSpace(note); n != "" {
		fmt.Fprintf(&b, "\n### Note from requester\n\n%s\n", n)
	}
	return strings.TrimSpace(b.String())
}

func attachedOrderOrMetaChanged(prev, next []AttachedIssue) bool {
	if len(prev) != len(next) {
		return true
	}
	for i := range prev {
		if !strings.EqualFold(prev[i].Ref, next[i].Ref) || prev[i].Title != next[i].Title || prev[i].State != next[i].State {
			return true
		}
	}
	return false
}

func UpdateIssues(home record.Home, req string, next []ghissue.Issue, note string, opts Options) (Result, error) {
	if err := opts.validate(); err != nil {
		return Result{}, err
	}
	return locked(home, req, func() (Result, error) {
		st, err := loadState(home, req)
		if err != nil {
			return Result{}, err
		}
		if st == nil {
			return Result{}, fmt.Errorf("request %s has no conversation yet: start it first", req)
		}
		if st.Confirmed != nil {
			return Result{}, fmt.Errorf("request %s is already confirmed; a change to it is a new request", req)
		}
		if st.Product != nil && st.Draft != nil && onStaging(st.Product.Dir, *st.Draft) {
			return Result{}, fmt.Errorf("request %s: its spec is already on %s, a confirm stopped before it was saved; confirm again to finish it", req, product.StagingBranchOf(st.Product.Dir))
		}
		var prodRepo, prodDir string
		if st.Product != nil {
			fresh, err := loadProduct(st.Product.Dir)
			if err != nil {
				return Result{}, err
			}
			fresh.Paused, fresh.MustHaves = st.Product.Paused, st.Product.MustHaves
			st.Product = fresh
			prodRepo = fresh.Repository
			prodDir = fresh.Dir
		} else if opts.Repository != "" {
			prodRepo = opts.Repository
		}
		maxIssues := resolveMaxIssues(opts.MaxIssues, prodDir)
		normalized, err := ghissue.NormalizeIssues(next, prodRepo, maxIssues)
		if err != nil {
			return Result{}, err
		}

		prevByRef := make(map[string]AttachedIssue, len(st.Issues))
		for _, cur := range st.Issues {
			prevByRef[strings.ToLower(cur.Ref)] = cur
		}
		nextSet := make(map[string]bool, len(normalized))
		for _, iss := range normalized {
			nextSet[strings.ToLower(iss.Ref)] = true
		}

		now := opts.now()
		stamp := now.UTC().Format(time.RFC3339)
		nextTurn := st.Turns + 1
		var addedIssues []ghissue.Issue
		var addedRefs, removedRefs []string
		nextAttached := make([]AttachedIssue, 0, len(normalized))

		for _, iss := range normalized {
			key := strings.ToLower(iss.Ref)
			if existing, ok := prevByRef[key]; ok {
				if iss.Title != "" {
					existing.Title = iss.Title
				}
				if iss.State != "" {
					existing.State = iss.State
				}
				nextAttached = append(nextAttached, existing)
				continue
			}
			addedIssues = append(addedIssues, iss)
			addedRefs = append(addedRefs, iss.Ref)
			snap, serr := iss.SnapshotJSON()
			if serr != nil {
				return Result{}, serr
			}
			evRef, eerr := home.Evidence(req, "", Role, issueEvidenceName(iss.Ref, false), snap)
			if eerr != nil {
				return Result{}, eerr
			}
			nextAttached = append(nextAttached, toAttachedIssue(iss, nextTurn, stamp, evRef.Path))
		}
		for _, cur := range st.Issues {
			if !nextSet[strings.ToLower(cur.Ref)] {
				removedRefs = append(removedRefs, cur.Ref)
			}
		}

		reordered := attachedOrderOrMetaChanged(st.Issues, nextAttached)
		st.MaxIssues = maxIssues
		if len(addedRefs) == 0 && len(removedRefs) == 0 && strings.TrimSpace(note) == "" {
			if reordered {
				manifestBytes, err := json.MarshalIndent(nextAttached, "", "  ")
				if err != nil {
					return Result{}, err
				}
				if _, err := home.Evidence(req, "", Role, "github-issues.json", manifestBytes); err != nil {
					return Result{}, err
				}
				st.Issues = nextAttached
			}
			if err := saveState(home, req, st); err != nil {
				return Result{}, err
			}
			return resultOf(home, req, st, "", record.Ref{}), nil
		}

		manifestBytes, err := json.MarshalIndent(nextAttached, "", "  ")
		if err != nil {
			return Result{}, err
		}
		if _, err := home.Evidence(req, "", Role, "github-issues.json", manifestBytes); err != nil {
			return Result{}, err
		}
		st.Issues = nextAttached
		catOpts := opts
		catOpts.ProductType = st.ProductType
		cat, err := loadCatalogue(catOpts)
		if err != nil {
			return Result{}, err
		}

		msgText := buildIssuesUpdateText(addedIssues, removedRefs, nextAttached, maxIssues, note)
		st.Turns++
		st.Messages = append(st.Messages, message{From: "person", Text: msgText, Turn: st.Turns})
		st.Pending = true
		detail := map[string]any{
			"turn":    st.Turns,
			"by":      opts.person(),
			"text":    msgText,
			"sources": sourceEntries(st.Issues),
		}
		if len(addedRefs) > 0 {
			detail["issues_added"] = addedRefs
		}
		if len(removedRefs) > 0 {
			detail["issues_removed"] = removedRefs
		}
		if _, err := home.Append(req, record.Event{Role: Role, Type: record.EvInput, Detail: detail}); err != nil {
			return Result{}, err
		}
		if err := saveState(home, req, st); err != nil {
			return Result{}, err
		}
		return executeTurn(home, req, st, cat, opts, now)
	})
}

func issuesPromptSection(st *state) string {
	maxN := st.MaxIssues
	if maxN <= 0 {
		dir := ""
		if st.Product != nil {
			dir = st.Product.Dir
		}
		maxN = resolveMaxIssues(0, dir)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\n## Attached GitHub issues (%d of %d)\n\n", len(st.Issues), maxN)
	for _, iss := range st.Issues {
		title := cmp.Or(strings.TrimSpace(iss.Title), iss.Ref)
		stateTag := cmp.Or(iss.State, "open")
		if iss.URL != "" {
			fmt.Fprintf(&b, "- %s (%s): %s (%s)\n", iss.Ref, stateTag, oneLineText(title), iss.URL)
		} else {
			fmt.Fprintf(&b, "- %s (%s): %s\n", iss.Ref, stateTag, oneLineText(title))
		}
	}
	b.WriteString("\nAttached GitHub issues are partial starting context only, never complete specifications on their own. " +
		"Ask clarifying questions with concrete suggestions for anything underspecified or missing (acceptance criteria, user journeys, " +
		"error states, UI details, or scope limits), and reconcile differences across multiple issues rather than assuming requirements silently.\n")
	return b.String()
}
