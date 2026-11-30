package board

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// SyncResult is what one sync did.
type SyncResult struct {
	Imported  int
	Updated   int
	Pushed    int
	Conflicts int
	Moved     int
	// Skipped says why the sync did nothing at all ("" when it ran).
	Skipped  string
	Notes    []string
	Warnings []string
}

const maxPushesPerSync = 20

// Sync brings the board and GitHub together: it pulls the issues changed since the last watermark, pushes the
// cards GitHub has not seen, and lets the automations act on what the conversations and pull requests did.
// Calls are bounded: pages per sync, pushes per sync, one pass per MinSyncInterval, and a rate limit pauses the
// listener until GitHub says it may continue.
func (s *Service) Sync(ctx context.Context, p Project, actor Actor) (SyncResult, error) {
	var res SyncResult
	err := s.Store.db.WithLease(ctx, "board-sync:"+p.Name, 3*time.Minute, false, func(ctx context.Context, _ *db.Lease) error {
		var err error
		res, err = s.syncLocked(ctx, p, actor)
		return err
	})
	if errors.Is(err, db.ErrLeaseHeld) {
		return SyncResult{Skipped: "Another sync of this board is running."}, nil
	}
	return res, err
}

func (s *Service) syncLocked(ctx context.Context, p Project, actor Actor) (SyncResult, error) {
	var res SyncResult
	st, err := s.Store.Sync(ctx, p.Name)
	if err != nil {
		return res, err
	}
	now := s.now()
	if st.LastSyncedAt != nil && now.Sub(*st.LastSyncedAt) < s.MinSyncInterval {
		res.Skipped = "The board synced a moment ago."
		return res, nil
	}
	gh := s.ghOn(p)
	if gh && st.RetryAfter.After(now) {
		gh = false
		res.Warnings = append(res.Warnings, "GitHub rate limit: syncing resumes at "+st.RetryAfter.UTC().Format("15:04 MST")+".")
	}
	if gh && s.enabled(ctx, p, AutoListen) {
		if err := s.pull(ctx, p, actor, &st, &res); err != nil {
			res.Warnings = append(res.Warnings, "Could not read GitHub issues: "+err.Error())
			gh = !isLimited(err)
		}
	}
	if gh {
		s.pushPending(ctx, p, &res)
	}
	s.reconcile(ctx, p, actor, gh, &res)
	if st2, err := s.Store.Sync(ctx, p.Name); err == nil {
		st2.LastSyncedAt = &now
		if gh {
			st2.LastError = ""
		}
		_ = s.Store.SaveSync(ctx, st2)
	}
	return res, nil
}

func isLimited(err error) bool {
	var rl *RateLimitError
	return errors.As(err, &rl)
}

// pull reads the issues GitHub changed since the watermark. Issues arrive oldest change first, so the watermark
// only moves forward and a sync cut short by the page or rate limit resumes where it stopped.
func (s *Service) pull(ctx context.Context, p Project, actor Actor, st *SyncState, res *SyncResult) error {
	var since time.Time
	if st.Since != nil {
		since = *st.Since
	}
	watermark := since
	firstETag := ""
	notModified := false
	maxPages := max(s.MaxPages, 1)
	var failure error
	for page := 1; page <= maxPages; {
		pg, err := s.GitHub.ListChanged(ctx, p.Repository, ListQuery{Since: since, ETag: st.ETag, Page: page})
		if err != nil {
			failure = err
			break
		}
		if pg.NotModified {
			notModified = true
			break
		}
		if page == 1 {
			firstETag = pg.ETag
		}
		for _, remote := range pg.Issues {
			s.applyRemote(ctx, p, actor, remote, res)
		}
		for _, remote := range pg.Issues {
			if remote.UpdatedAt.After(watermark) {
				watermark = remote.UpdatedAt
			}
		}
		if pg.Rate.Known && pg.Rate.Remaining <= 5 {
			st.RetryAfter = pg.Rate.Reset
			break
		}
		if pg.NextPage == 0 {
			break
		}
		page = pg.NextPage
	}
	var rl *RateLimitError
	if errors.As(failure, &rl) {
		st.RetryAfter = rl.RetryAfter
	}
	cur, err := s.Store.Sync(ctx, p.Name)
	if err != nil {
		return err
	}
	cur.RetryAfter = st.RetryAfter
	switch {
	case failure != nil:
		cur.LastError = failure.Error()
	case notModified:
		cur.LastError = ""
	default:
		if !watermark.IsZero() {
			w := watermark
			cur.Since = &w
		}
		cur.ETag = ""
		if watermark.Equal(since) {
			cur.ETag = firstETag
		}
		cur.LastError = ""
	}
	if err := s.Store.SaveSync(ctx, cur); err != nil {
		return err
	}
	*st = cur
	return failure
}

func fieldsOf(c Content) map[string]any {
	return map[string]any{"title": c.Title, "description": c.Body, "labels": c.Labels, "assignee": c.Assignee}
}

func diffFields(a, b Content) []string {
	var out []string
	if a.Title != b.Title {
		out = append(out, "title")
	}
	if a.Body != b.Body {
		out = append(out, "description")
	}
	if !slices.Equal(a.Labels, b.Labels) {
		out = append(out, "labels")
	}
	if a.Assignee != b.Assignee {
		out = append(out, "assignee")
	}
	return out
}

func remoteContent(local Issue, remote GHIssue) Content {
	c := Content{Title: remote.Title, Body: StripMarker(remote.Body), Labels: remote.Labels, Assignee: local.Assignee, PRURL: local.PRURL}
	if c.Labels == nil {
		c.Labels = []string{}
	}
	if local.Assignee == "" || GitHubLogin(local.Assignee) != "" {
		c.Assignee = ""
		if len(remote.Assignees) > 0 {
			c.Assignee = GitHubPrefix + remote.Assignees[0]
		}
	}
	return c
}

func (s *Service) applyRemote(ctx context.Context, p Project, actor Actor, remote GHIssue, res *SyncResult) {
	local, err := s.Store.ByGitHub(ctx, p.Repository, remote.Number)
	if errors.Is(err, ErrNotFound) {
		s.adoptRemote(ctx, p, actor, remote, res)
		return
	}
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Could not read card for GitHub #%d: %v", remote.Number, err))
		return
	}
	if local.GitHub != nil && !remote.UpdatedAt.After(local.GitHub.UpdatedAt) {
		return
	}
	now := s.now()
	next := remoteContent(local, remote)
	col := local.Column
	factory := HasLabel(remote.Labels, LabelFactory)
	switch {
	case factory:
		col = factoryColumn(remote.State, remote.Labels, local.Column)
		s.linkRequest(ctx, p, local, remote.Body)
	case remote.State == "closed" && col != Done:
		col = Done
	case remote.State != "closed" && col == Done:
		col = Backlog
	}
	differs := diffFields(Content{Title: local.Title, Body: local.Body, Labels: local.Labels, Assignee: local.Assignee}, next)
	if len(differs) == 0 && col == local.Column {
		_ = s.Store.MarkSynced(ctx, local.ID, remote.UpdatedAt, now)
		return
	}
	if local.Dirty() {
		res.Conflicts++
		remoteWins := remote.UpdatedAt.After(local.UpdatedAt)
		winner := "board"
		if remoteWins {
			winner = "github"
		}
		s.audit(ctx, p, Audit{By: "sync", Action: "sync-conflict", Issue: local.ID, Number: local.Number, Detail: map[string]any{
			"winner": winner, "fields": differs, "board": fieldsOf(Content{Title: local.Title, Body: local.Body, Labels: local.Labels, Assignee: local.Assignee}),
			"github": fieldsOf(next), "boardEditedAt": local.UpdatedAt, "githubEditedAt": remote.UpdatedAt,
		}})
		if !remoteWins {
			link := *local.GitHub
			link.UpdatedAt = remote.UpdatedAt
			_ = s.Store.Link(ctx, local.ID, link)
			return
		}
	}
	if err := s.Store.Pull(ctx, local.ID, next, col, col == Done, remote.UpdatedAt, now); err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Could not apply GitHub #%d: %v", remote.Number, err))
		return
	}
	res.Updated++
	detail := map[string]any{"fields": differs, "github": remote.Number}
	if col != local.Column {
		detail["from"], detail["to"] = string(local.Column), string(col)
	}
	s.audit(ctx, p, Audit{At: now, By: "sync", Action: "pulled", Issue: local.ID, Number: local.Number, Detail: detail})
}

// adoptRemote handles a GitHub issue the board has no card for: one of our own whose create answer was lost (found
// by its marker), one the factory opened (it lands in the column its status label names, linked to its conversation,
// and is never planned: the factory is already working on it), or a new issue to import into Backlog.
func (s *Service) adoptRemote(ctx context.Context, p Project, actor Actor, remote GHIssue, res *SyncResult) {
	now := s.now()
	link := GitHubLink{Repository: p.Repository, Number: remote.Number, URL: remote.URL, NodeID: remote.NodeID, UpdatedAt: remote.UpdatedAt, SyncedAt: now}
	if id := markerID(remote.Body); id != "" {
		if own, err := s.Store.Get(ctx, p.Name, id); err == nil && own.GitHub == nil {
			if err := s.Store.Link(ctx, own.ID, link); err == nil {
				s.audit(ctx, p, Audit{By: "sync", Action: "linked", Issue: own.ID, Number: own.Number, Detail: map[string]any{"github": remote.Number}})
			}
			return
		}
	}
	factory := HasLabel(remote.Labels, LabelFactory)
	if remote.State == "closed" && !factory {
		return
	}
	assignee := ""
	if len(remote.Assignees) > 0 {
		assignee = GitHubPrefix + remote.Assignees[0]
	}
	labels := remote.Labels
	if labels == nil {
		labels = []string{}
	}
	in := NewIssue{ID: s.newID(), Project: p.Name, Title: remote.Title, Body: StripMarker(remote.Body), Column: Backlog,
		Assignee: assignee, Labels: labels, CreatedBy: "github", Now: now, GitHub: &link}
	detail := map[string]any{"github": remote.Number}
	if factory {
		in.Column = factoryColumn(remote.State, labels, Backlog)
		in.Closed = in.Column == Done
		var lane string
		in.RequestID, lane = FactoryMarker(remote.Body)
		detail["factory"], detail["lane"], detail["request"] = true, lane, in.RequestID
	}
	iss, err := s.Store.Insert(ctx, in)
	if db.IsUnique(err, "") {
		return
	}
	if err != nil {
		res.Warnings = append(res.Warnings, fmt.Sprintf("Could not import GitHub #%d: %v", remote.Number, err))
		return
	}
	res.Imported++
	detail["title"] = iss.Title
	s.audit(ctx, p, Audit{At: now, By: "sync", Action: "imported", Issue: iss.ID, Number: iss.Number, Detail: detail})
	s.noteRun(ctx, p, AutoListen, fmt.Sprintf("Imported GitHub #%d as #%d", remote.Number, iss.Number))
	if !factory && s.enabled(ctx, p, AutoPlan) {
		out := Outcome{Issue: iss}
		s.plan(ctx, p, actor, &out)
		res.Notes = append(res.Notes, out.Notes...)
		res.Warnings = append(res.Warnings, out.Warnings...)
	}
}

func (s *Service) pushPending(ctx context.Context, p Project, res *SyncResult) {
	issues, err := s.Store.List(ctx, p.Name)
	if err != nil {
		res.Warnings = append(res.Warnings, "Could not list cards to push: "+err.Error())
		return
	}
	n := 0
	for _, iss := range issues {
		if iss.GitHub != nil && !iss.Dirty() {
			continue
		}
		if n >= maxPushesPerSync {
			break
		}
		n++
		out := Outcome{Issue: iss}
		if err := s.push(ctx, p, &out); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Could not push #%d to GitHub: %v", iss.Number, err))
			if isLimited(err) {
				return
			}
			continue
		}
		res.Pushed++
	}
}

// reconcile collects the cards a person marked ready, then reads each active card's conversation and pull request:
// it links the pull request, derives Confidence, and runs the Implement, Verify and Done automations. With gh false it
// only reads the factory. A card the factory opened keeps to the factory's own labels: its pull request is the
// factory's business, so the Verify automations leave it alone.
func (s *Service) reconcile(ctx context.Context, p Project, actor Actor, gh bool, res *SyncResult) {
	issues, err := s.Store.List(ctx, p.Name)
	if err != nil {
		res.Warnings = append(res.Warnings, "Could not list cards: "+err.Error())
		return
	}
	started, waiting := 0, 0
	for _, iss := range issues {
		if !iss.Ready() || started < maxCollectPerSync {
			switch s.settleReady(ctx, p, actor, iss, res) {
			case collectStarted:
				started++
				continue
			case collectWaiting:
				waiting++
			}
		}
		if iss.Column == Done || (iss.RequestID == "" && iss.PRURL == "") {
			continue
		}
		s.reconcileCard(ctx, p, actor, iss, &gh, res)
	}
	if waiting > 0 {
		res.Notes = append(res.Notes, waitingNote(waiting))
	}
}

func (s *Service) reconcileCard(ctx context.Context, p Project, actor Actor, iss Issue, gh *bool, res *SyncResult) {
	sig := Signals{}
	if iss.RequestID != "" && s.Factory != nil {
		cs, ok, err := s.Factory.Signals(ctx, iss.RequestID)
		switch {
		case err != nil:
			res.Warnings = append(res.Warnings, fmt.Sprintf("Could not read the conversation of #%d: %v", iss.Number, err))
		case ok:
			sig = Signals{Conversation: true, Confirmed: cs.Confirmed, Tasks: cs.Tasks, CriteriaMet: cs.CriteriaMet, CriteriaTotal: cs.CriteriaTotal, AdvisoryFindings: cs.AdvisoryFindings}
			if cs.PRURL != "" && iss.PRURL == "" {
				if err := s.Store.SetPR(ctx, iss.ID, cs.PRURL); err == nil {
					iss.PRURL = cs.PRURL
					s.audit(ctx, p, Audit{By: "sync", Action: "pr-linked", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"url": cs.PRURL}})
				}
			}
		}
	}
	if *gh && iss.PRURL != "" && !iss.Factory() {
		if n, ok := parsePR(iss.PRURL, p.Repository); ok {
			if err := s.reconcilePR(ctx, p, actor, &iss, n, &sig, res); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Could not read the pull request of #%d: %v", iss.Number, err))
				if isLimited(err) {
					var rl *RateLimitError
					errors.As(err, &rl)
					s.backoff(ctx, p, rl.RetryAfter, err.Error())
					*gh = false
				}
			}
		}
	}
	n, _ := Score(sig)
	_ = s.Store.SetConfidence(ctx, iss.ID, n)
}

func (s *Service) reconcilePR(ctx context.Context, p Project, actor Actor, iss *Issue, number int, sig *Signals, res *SyncResult) error {
	pr, err := s.GitHub.PullRequest(ctx, p.Repository, number)
	if err != nil {
		return err
	}
	if pr.Merged {
		if iss.Column != Done && s.enabled(ctx, p, AutoClose) {
			if err := s.autoMove(ctx, p, iss, Done, AutoClose, fmt.Sprintf("Closed #%d: pull request #%d merged", iss.Number, number), res); err != nil {
				return err
			}
		}
		return nil
	}
	if pr.State == "closed" {
		return nil
	}
	if iss.Column == Implement && s.enabled(ctx, p, AutoImplement) {
		if err := s.autoMove(ctx, p, iss, Verify, AutoImplement, fmt.Sprintf("Moved #%d to Verify: pull request #%d is open", iss.Number, number), res); err != nil {
			return err
		}
	}
	if pr.HeadSHA == "" {
		return nil
	}
	checks, err := s.GitHub.Checks(ctx, p.Repository, pr.HeadSHA)
	if err != nil {
		return err
	}
	sig.ChecksPassed, sig.ChecksTotal = checks.Counts()
	if iss.Column != Verify || iss.RequestID == "" || s.Factory == nil || !actor.CanRun {
		return nil
	}
	state, err := s.Store.CardState(ctx, p.Name, iss.ID)
	if err != nil {
		return err
	}
	if failed := checks.Failed(); len(failed) > 0 && s.enabled(ctx, p, AutoChecks) &&
		!slices.Contains(state.FixedSHAs, pr.HeadSHA) && state.FixAttempts < MaxFixAttempts {
		if err := s.Factory.Steer(ctx, actor, iss.RequestID, checksHint(failed, pr)); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("Could not ask the factory to fix the checks of #%d: %v", iss.Number, err))
		} else {
			_ = s.Store.UpdateCardState(ctx, p.Name, iss.ID, func(c *CardState) {
				c.FixedSHAs = append(c.FixedSHAs, pr.HeadSHA)
				c.FixAttempts++
			})
			note := fmt.Sprintf("Asked the factory to fix %d failing check%s on #%d", len(failed), plural(len(failed)), iss.Number)
			s.audit(ctx, p, Audit{By: "automation", Action: "fix-checks", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"sha": pr.HeadSHA, "failed": len(failed)}})
			s.noteRun(ctx, p, AutoChecks, note)
			res.Notes = append(res.Notes, note+".")
			return nil
		}
	}
	if s.enabled(ctx, p, AutoComments) && state.CommentRounds < MaxCommentRounds {
		comments, err := s.GitHub.PullComments(ctx, p.Repository, number, state.LastCommentAt)
		if err != nil {
			return err
		}
		if len(comments) > 0 {
			var latest time.Time
			for _, c := range comments {
				if c.At.After(latest) {
					latest = c.At
				}
			}
			if err := s.Factory.Steer(ctx, actor, iss.RequestID, commentsHint(comments, pr)); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Could not ask the factory to address the comments on #%d: %v", iss.Number, err))
				return nil
			}
			_ = s.Store.UpdateCardState(ctx, p.Name, iss.ID, func(c *CardState) {
				c.LastCommentAt = latest
				c.CommentRounds++
			})
			note := fmt.Sprintf("Asked the factory to address %d comment%s on #%d", len(comments), plural(len(comments)), iss.Number)
			s.audit(ctx, p, Audit{By: "automation", Action: "address-comments", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"comments": len(comments)}})
			s.noteRun(ctx, p, AutoComments, note)
			res.Notes = append(res.Notes, note+".")
		}
	}
	return nil
}

// autoMove is a move an automation makes: it lands at the end of the column and is audited as the automation's.
func (s *Service) autoMove(ctx context.Context, p Project, iss *Issue, to Column, key, note string, res *SyncResult) error {
	cards, err := s.Store.columnCards(ctx, p.Name, to, iss.ID)
	if err != nil {
		return err
	}
	pos, _ := positionBefore(cards, "")
	now := s.now()
	closed, wasClosed := to == Done, iss.Column == Done
	quiet := !iss.Dirty() && closed == wasClosed
	if err := s.Store.Place(ctx, iss.ID, to, pos, closed, now, quiet); err != nil {
		return err
	}
	s.audit(ctx, p, Audit{At: now, By: "automation", Action: "moved", Issue: iss.ID, Number: iss.Number, Detail: map[string]any{"from": string(iss.Column), "to": string(to), "automation": key}})
	s.noteRun(ctx, p, key, note)
	res.Moved++
	res.Notes = append(res.Notes, note+".")
	iss.Column = to
	if !quiet {
		fresh, err := s.Store.Get(ctx, p.Name, iss.ID)
		if err == nil {
			out := Outcome{Issue: fresh}
			if perr := s.push(ctx, p, &out); perr != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("Could not close the GitHub issue of #%d: %v", iss.Number, perr))
			}
			*iss = out.Issue
			iss.Column = to
		}
	}
	return nil
}

// Detail is everything the issue drawer shows.
type Detail struct {
	Issue        Issue
	Conversation *ConvSignals
	Pull         *GHPull
	Checks       []GHCheck
	Parts        []Part
	Confidence   int
	History      []Audit
	Warnings     []string
}

// Detail reads one card with its conversation, pull request, checks and history. GitHub being unreachable
// leaves those parts out with a warning instead of failing the card.
func (s *Service) Detail(ctx context.Context, p Project, id string) (Detail, error) {
	iss, err := s.Store.Get(ctx, p.Name, id)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Issue: iss}
	sig := Signals{}
	if iss.RequestID != "" && s.Factory != nil {
		cs, ok, err := s.Factory.Signals(ctx, iss.RequestID)
		switch {
		case err != nil:
			d.Warnings = append(d.Warnings, "Could not read the conversation: "+err.Error())
		case ok:
			d.Conversation = &cs
			sig = Signals{Conversation: true, Confirmed: cs.Confirmed, Tasks: cs.Tasks, CriteriaMet: cs.CriteriaMet, CriteriaTotal: cs.CriteriaTotal, AdvisoryFindings: cs.AdvisoryFindings}
		}
	}
	if iss.PRURL != "" && s.ghOn(p) {
		if n, ok := parsePR(iss.PRURL, p.Repository); ok {
			pr, err := s.GitHub.PullRequest(ctx, p.Repository, n)
			if err != nil {
				d.Warnings = append(d.Warnings, "Could not read the pull request: "+err.Error())
			} else {
				d.Pull = &pr
				if pr.HeadSHA != "" {
					checks, err := s.GitHub.Checks(ctx, p.Repository, pr.HeadSHA)
					if err != nil {
						d.Warnings = append(d.Warnings, "Could not read the status checks: "+err.Error())
					} else {
						d.Checks = checks.Checks
						sig.ChecksPassed, sig.ChecksTotal = checks.Counts()
					}
				}
			}
		}
	}
	d.Confidence, d.Parts = Score(sig)
	if d.History, err = s.Store.AuditOf(ctx, p.Name, id, 30); err != nil {
		return d, err
	}
	return d, nil
}

// Summary renders an audit entry as a sentence for the history list.
func (a Audit) Summary() string {
	str := func(k string) string {
		v, _ := a.Detail[k].(string)
		return v
	}
	switch a.Action {
	case "created":
		return "Created the issue"
	case "moved":
		s := fmt.Sprintf("Moved from %s to %s", Column(str("from")).Name(), Column(str("to")).Name())
		if k := str("automation"); k != "" {
			s += " (" + k + ")"
		}
		return s
	case "reordered":
		return "Reordered in " + Column(str("to")).Name()
	case "edited":
		if f, ok := a.Detail["fields"].([]any); ok {
			names := make([]string, 0, len(f))
			for _, n := range f {
				if sn, ok := n.(string); ok {
					names = append(names, sn)
				}
			}
			return "Edited " + strings.Join(names, ", ")
		}
		return "Edited the issue"
	case "imported":
		return "Imported from GitHub"
	case "linked":
		return "Linked to its GitHub issue"
	case "pushed-created":
		return "Created the issue on GitHub"
	case "pushed":
		return "Sent changes to GitHub"
	case "pulled":
		return "Took changes from GitHub"
	case "push-failed":
		return "GitHub did not take the change: " + str("error")
	case "sync-conflict":
		return "GitHub and the board both changed it; the " + str("winner") + " version won"
	case "commented":
		return "Left a comment"
	case "conversation-started":
		return "Started a conversation"
	case "build-started":
		return "The Implement agent started building"
	case "pr-linked":
		return "Linked the pull request"
	case "request-linked":
		return "Linked to the factory's conversation"
	case "marked-ready":
		return "Marked ready for the factory"
	case "unmarked-ready":
		return "Took it off the factory's list"
	case "collected":
		return "The factory collected it"
	case "fix-checks":
		return "Asked the factory to fix failing checks"
	case "address-comments":
		return "Asked the factory to address pull request comments"
	}
	return a.Action
}
