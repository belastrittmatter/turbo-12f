package rolecontext

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func Open(home record.Home, req, text string, opts Options) error {
	if err := opts.validate(); err != nil {
		return err
	}
	clean := strings.TrimSpace(text)
	imgs, err := imginput.ValidateFiles(opts.Images)
	if err != nil {
		return err
	}
	repoSlug := strings.TrimSpace(opts.Repository)
	maxIssues := resolveMaxIssues(opts.MaxIssues, opts.ProjectDir)
	startIssues, legacySnap, err := normalizeStartIssues(opts, repoSlug, maxIssues)
	if err != nil {
		return err
	}
	openedTitle, turnText := resolveStartTextAndTitle(clean, opts, startIssues)
	if turnText == "" && len(imgs) == 0 {
		return fmt.Errorf("the request is empty: say what you want built or attach an image")
	}
	stamp := opts.now().UTC().Format(time.RFC3339)
	_, err = locked(home, req, func() (Result, error) {
		if home.RequestExists(req) {
			return Result{}, fmt.Errorf("request %s already exists", req)
		}
		_, err := openRequest(home, req, openedTitle, imgs, nil, opts, repoSlug, startIssues, legacySnap, stamp)
		return Result{}, err
	})
	return err
}

func openRequest(home record.Home, req, openedTitle string, imgs []imginput.Input, prodCtx *projectContext, opts Options, repoSlug string, startIssues []ghissue.Issue, legacySnap []byte, stamp string) ([]AttachedIssue, error) {
	title := snippet(openedTitle, 80)
	if title == "" && len(imgs) > 0 {
		title = imageFallbackTitle(imgs)
	}
	opened := map[string]any{"title": title, "opened_by": opts.person()}
	if opts.DraftTeam != "" {
		opened["team"] = opts.DraftTeam
	}
	prodBranch := ""
	if prodCtx != nil {
		prodBranch = prodCtx.DefaultBranch
	}
	if repoSlug != "" {
		repoInfo := map[string]any{
			"slug": repoSlug,
			"url":  "https://github.com/" + repoSlug,
		}
		if branch := cmp.Or(strings.TrimSpace(prodBranch), strings.TrimSpace(opts.DefaultBranch)); branch != "" {
			repoInfo["default_branch"] = branch
		}
		opened["repository"] = repoInfo
	}
	if len(startIssues) > 0 {
		prelim := make([]AttachedIssue, 0, len(startIssues))
		for _, iss := range startIssues {
			prelim = append(prelim, toAttachedIssue(iss, 1, stamp, ""))
		}
		entries := sourceEntries(prelim)
		opened["source"] = entries[0]
		opened["sources"] = entries
	} else if opts.Source != "" {
		opened["source"] = map[string]any{"ref": opts.Source}
	}
	if _, err := home.Create(req, opened); err != nil {
		return nil, err
	}
	return recordStartIssueEvidence(home, req, opts, startIssues, legacySnap, stamp)
}

func Start(home record.Home, req, text string, opts Options) (Result, error) {
	clean := strings.TrimSpace(text)
	if clean == "" && opts.Issue == nil && len(opts.Issues) == 0 && len(opts.Images) == 0 {
		return Result{}, fmt.Errorf("the request is empty: say what you want built or attach an image")
	}
	return locked(home, req, func() (Result, error) { return runTurn(home, req, clean, opts, true) })
}

func Answer(home record.Home, req, text string, opts Options) (Result, error) {
	return locked(home, req, func() (Result, error) { return runTurn(home, req, text, opts, false) })
}

func runTurn(home record.Home, req, text string, opts Options, first bool) (Result, error) {
	if err := opts.validate(); err != nil {
		return Result{}, err
	}
	clean := strings.TrimSpace(text)
	imgs, err := imginput.ValidateFiles(opts.Images)
	if err != nil {
		return Result{}, err
	}
	if first && clean == "" && opts.Issue == nil && len(opts.Issues) == 0 && len(imgs) == 0 {
		return Result{}, fmt.Errorf("the request is empty: say what you want built or attach an image")
	}
	started := opts.now()

	var st *state
	turnText := clean
	if first {
		var prodCtx *projectContext
		if opts.ProjectDir != "" {
			if prodCtx, err = loadProject(opts.ProjectDir); err != nil {
				return Result{}, err
			}
			if prodCtx.Paused, err = pausedOnProject(home, prodCtx.Dir); err != nil {
				return Result{}, err
			}
		}
		prodRepo, prodDir := "", ""
		if prodCtx != nil {
			prodRepo, prodDir = prodCtx.Repository, prodCtx.Dir
		}
		repoSlug := cmp.Or(strings.TrimSpace(opts.Repository), strings.TrimSpace(prodRepo))
		maxIssues := resolveMaxIssues(opts.MaxIssues, prodDir)
		startIssues, legacySnap, err := normalizeStartIssues(opts, repoSlug, maxIssues)
		if err != nil {
			return Result{}, err
		}
		var openedTitle string
		openedTitle, turnText = resolveStartTextAndTitle(turnText, opts, startIssues)
		if turnText == "" && len(imgs) == 0 {
			return Result{}, fmt.Errorf("the request is empty: say what you want built or attach an image")
		}

		stamp := started.UTC().Format(time.RFC3339)
		var attached []AttachedIssue
		if !home.RequestExists(req) {
			var err error
			if attached, err = openRequest(home, req, openedTitle, imgs, prodCtx, opts, repoSlug, startIssues, legacySnap, stamp); err != nil {
				return Result{}, err
			}
		} else {
			evPaths, err := existingIssueEvidencePaths(home, req)
			if err != nil {
				return Result{}, err
			}
			single := len(startIssues) == 1
			for _, iss := range startIssues {
				evPath := evPaths[issueEvidenceName(iss.Ref, single)]
				attached = append(attached, toAttachedIssue(iss, 1, stamp, evPath))
			}
		}
		if prev, err := loadState(home, req); err != nil {
			return Result{}, err
		} else if prev != nil {
			return Result{}, fmt.Errorf("request %s already has a conversation: answer it instead", req)
		}
		typ := opts.ProjectType
		if typ == "" {
			typ = DefaultProjectType
		}
		st = &state{Version: 1, ProjectType: typ, TypeGiven: opts.ProjectType != "", Issues: attached, MaxIssues: maxIssues}
		if prodCtx != nil {
			st.Project = prodCtx
			st.MustHaves = st.Project.MustHaves
			if opts.ProjectType == "" && st.Project.Type != "" {
				st.ProjectType = st.Project.Type
			}
		}
	} else {
		if st, err = loadState(home, req); err != nil {
			return Result{}, err
		}
		if st == nil {
			return Result{}, fmt.Errorf("request %s has no conversation yet: start it first", req)
		}
		if st.Confirmed != nil {
			return Result{}, fmt.Errorf("request %s is already confirmed; a change to it is a new request", req)
		}
		if st.Project != nil && st.Draft != nil && onStaging(st.Project.Dir, *st.Draft) {
			return Result{}, fmt.Errorf("request %s: its spec is already on %s, a confirm stopped before it was saved; confirm again to finish it", req, project.StagingBranchOf(st.Project.Dir))
		}
		if st.Project != nil {
			fresh, err := loadProject(st.Project.Dir)
			if err != nil {
				return Result{}, err
			}
			fresh.Paused, fresh.MustHaves = st.Project.Paused, st.Project.MustHaves
			st.Project = fresh
		}
	}
	catOpts := opts
	catOpts.ProjectType = st.ProjectType
	cat, err := loadCatalogue(catOpts)
	if err != nil {
		return Result{}, err
	}
	if first {
		st.CatalogueVersion, st.CatalogueSHA256 = cat.Version, cat.SHA256
	}

	if turnText != "" || len(imgs) > 0 {
		var savedImgs []ImageAttachment
		for _, img := range imgs {
			ref, err := home.Evidence(req, "", Role, "context-"+img.Name, img.Data)
			if err != nil {
				return Result{}, err
			}
			savedImgs = append(savedImgs, ImageAttachment{Name: img.Name, MIMEType: img.MIMEType, Ref: ref})
		}
		st.Turns++
		st.Messages = append(st.Messages, message{From: "person", Text: turnText, Turn: st.Turns, Images: savedImgs})
		st.Pending = true
		detail := map[string]any{"turn": st.Turns, "by": opts.person(), "text": turnText}
		if opts.Issue != nil {
			detail["issue"] = opts.Issue.Ref
		}
		if first && len(st.Issues) > 0 {
			detail["sources"] = sourceEntries(st.Issues)
		}
		if len(savedImgs) > 0 {
			detail["images"] = eventImages(savedImgs)
		}
		if _, err := home.Append(req, record.Event{Role: Role, Type: record.EvInput, Detail: detail}); err != nil {
			return Result{}, err
		}
		if err := saveState(home, req, st); err != nil {
			return Result{}, err
		}
	} else if !st.Pending {
		return Result{}, fmt.Errorf("nothing to answer: say something, attach an image, or confirm")
	}

	return executeTurn(home, req, st, cat, opts, started)
}

func executeTurn(home record.Home, req string, st *state, cat loadedCatalogue, opts Options, started time.Time) (Result, error) {
	thisTurn, request, words, activeImgs := conversationOf(st)
	turnImages, err := loadTurnImages(home, req, activeImgs)
	if err != nil {
		return Result{}, err
	}
	handBack := handBackPhrase(thisTurn)
	handedBack := handBack != ""
	asked := questionKeys(st.Questions)
	choosing := st.Turns == 1 && st.Project == nil && !st.TypeGiven && st.Draft == nil
	events, err := home.Events(req)
	if err != nil {
		return Result{}, err
	}
	pinned := PendingMockComments(FoldMockComments(events))
	redrawRequested := PendingMockRedraw(events)
	redrawReason := mockRedrawReason(st, thisTurn, len(turnImages), len(pinned), redrawRequested, IsMockApproved(events))
	var kinds string
	if choosing {
		kinds = kindsPrompt(opts)
	}
	prompt := buildPrompt(st, cat, thisTurn, handedBack, kinds, pinned, redrawReason != "")
	var got *merged
	var lastRefusal string
	onCall := func(tool string, args map[string]any) (bool, string, bool) {
		if tool != ToolName {
			lastRefusal = fmt.Sprintf("the only tool is %s, not %q", ToolName, tool)
			return false, lastRefusal, false
		}
		if kind, _ := args["project_type"].(string); choosing && kind != "" && kind != st.ProjectType && slices.Contains(project.ProjectTypes, kind) {
			next, err := loadCatalogue(Options{ProjectType: kind, Catalogue: opts.Catalogue})
			if err != nil {
				lastRefusal = err.Error()
				return false, lastRefusal, false
			}
			cat, st.ProjectType, st.CatalogueVersion, st.CatalogueSHA256 = next, kind, next.Version, next.SHA256
			if err := saveState(home, req, st); err != nil {
				lastRefusal = err.Error()
				return false, lastRefusal, false
			}
			lastRefusal = fmt.Sprintf("You chose %s. Its catalogue replaces the one in your prompt; answer again with these entries "+
				"(id | question | default | other options | reason):\n\n%s", kind, next.prompt())
			return false, lastRefusal, false
		}
		m, err := check(cat, turnCheckInput{
			State:        st,
			Words:        words,
			Request:      request,
			Asked:        asked,
			HandBack:     handBack,
			RedrawReason: redrawReason,
		}, args)
		if err != nil {
			lastRefusal = err.Error()
			return false, lastRefusal, false
		}
		got = &m
		return true, "accepted", true
	}
	sessionID, err := nextSessionID(home, req, fmt.Sprintf("%03d-turn", st.Turns))
	if err != nil {
		return Result{}, err
	}
	kind := turnSession()
	if choosing {
		kind.rejections = omprpc.DefaultMaxRejections + 1
	}
	uiProgress("context: drafting requirements (turn %d)...", st.Turns)
	outcome, err := runSession(opts, logAt{home, req, fmt.Sprintf("turn-%d", st.Turns)}, kind, sessionID, prompt, turnImages, onCall)
	ended := opts.now()
	if err == nil && (outcome.Status != omprpc.StatusAccepted || got == nil) {
		detail := outcome.Detail
		if detail == "" {
			detail = lastRefusal
		}
		err = fmt.Errorf("the %s session ended %s: %s", opts.harness(), outcome.Status, detail)
	}
	if err != nil {
		return Result{}, failTurn(home, req, st, opts, outcome, started, ended, err)
	}
	return finishTurn(home, req, st, cat, opts, *got, outcome, handedBack, thisTurn, mockCommentIDs(pinned), redrawRequested, started, ended)
}

func finishTurn(home record.Home, req string, st *state, cat loadedCatalogue, opts Options, m merged, outcome omprpc.Outcome,
	handedBack bool, thisTurn string, addressed []string, redrawRequested bool, started, ended time.Time) (Result, error) {
	m.Change.Attachments = allAttachments(st)
	if err := home.DeleteFiles(record.RequestScope(req), DraftPrefix); err != nil {
		return Result{}, err
	}
	var plainRef record.Ref
	for _, f := range spec.Files(m.Change) {
		if _, err := home.Blob(req, DraftPrefix+"/"+f.Path, []byte(f.Content)); err != nil {
			return Result{}, err
		}
		if f.Path == "plain.md" {
			var err error
			name := fmt.Sprintf("context/turns/%03d/plain.md", st.Turns)
			if plainRef, err = home.Blob(req, name, []byte(f.Content)); err != nil {
				return Result{}, err
			}
		}
	}

	existing, err := home.Decisions(req)
	if err != nil {
		return Result{}, err
	}
	have := map[string]bool{}
	for _, d := range existing {
		have[d.ID] = true
	}
	var newDecisions []string
	for _, id := range m.Used {
		did := decisionID(id)
		if have[did] {
			continue
		}
		d, _ := cat.defaultFor(id)
		reason := d.Reason
		if handedBack {
			reason += fmt.Sprintf(" You asked us to decide (you said: %q).", snippet(thisTurn, 80))
		}
		if _, err := home.WriteDecision(record.Decision{
			ID: did, Request: req, Kind: "decided-for-you", Question: d.Question, Options: d.options(), Choice: d.Default,
			Reason: reason, By: factoryBy, DecidedForYou: true, Changeable: true,
		}); err != nil {
			return Result{}, err
		}
		newDecisions = append(newDecisions, did)
	}

	missing := m.MustHaves.Missing()
	ready := len(missing) == 0 && len(openPoints(m.Questions)) == 0
	text := composeMessage(cat, m.Message, m.Refused, m.Questions)
	if ready {
		uiProgress("context: plan is ready to confirm")
		text += "\n\nThe plan is ready. Read it in plain words in the plain view. If it is right, confirm it and we start."
	}

	st.Pending = false
	st.ChangeID = m.Change.ID
	st.MustHaves = m.MustHaves
	st.Used = m.Used
	st.Refused = m.Refused
	for i := range m.Questions {
		m.Questions[i].ID = questionID(st.Turns, i)
	}
	st.Questions = m.Questions
	st.Draft = &m.Change
	if m.MockUI != nil {
		st.MockUI = m.MockUI
		st.MockRev++
	}
	st.Messages = append(st.Messages, message{From: "factory", Text: text, Turn: st.Turns, Questions: slices.Clone(m.Questions)})
	if err := saveState(home, req, st); err != nil {
		return Result{}, err
	}

	if err := markMockAddressed(home, req, st.Turns, addressed, redrawRequested && m.MockUI != nil); err != nil {
		return Result{}, err
	}
	for _, q := range m.Questions {
		refused := false
		for _, k := range m.Refused {
			refused = refused || k == q.MustHave
		}
		qDetail := map[string]any{
			"id": q.ID, "turn": st.Turns, "must_have": q.MustHave, "text": q.Text, "why": q.Why, "recommended": q.Recommended, "refused": refused,
		}
		if q.Kind != "" {
			qDetail["kind"] = q.Kind
		}
		if len(q.Options) > 0 {
			qDetail["options"] = q.Options
		}
		if q.AllowCustom != nil {
			qDetail["allow_custom"] = *q.AllowCustom
		}
		if _, err := home.Append(req, record.Event{Role: Role, Type: record.EvQuestion, Detail: qDetail}); err != nil {
			return Result{}, err
		}
	}
	requirements, scenarios := 0, 0
	for _, l := range m.Change.Requirements() {
		requirements++
		scenarios += len(l.Requirement.Scenarios)
	}
	if _, err := home.Append(req, record.Event{Role: Role, Type: record.EvSpecWritten, Detail: map[string]any{
		"turn": st.Turns, "change": m.Change.ID, "draft": true, "requirements": requirements, "scenarios": scenarios,
		"missing": missing, "gate_open": !ready, "decided_for_you": newDecisions, "ref": map[string]any{
			"path": plainRef.Path, "sha256": plainRef.SHA256, "bytes": plainRef.Bytes,
		},
	}}); err != nil {
		return Result{}, err
	}

	report := record.RoleReport{
		Role: Role, Request: req, Step: fmt.Sprintf("turn-%d", st.Turns), Verdict: record.Pass,
		Did: []string{
			fmt.Sprintf("Read the person's words (turn %d)", st.Turns),
			"Ran one " + opts.harness() + " session and checked its typed answer",
			fmt.Sprintf("Wrote the draft change %s: %d requirements, %d scenarios", m.Change.ID, requirements, scenarios),
		},
		Done:    []string{"The draft passes the spec lint"},
		Next:    "Ask the person the open questions",
		Started: started, Ended: ended, Cost: costOf(opts, outcome, started, ended),
	}
	for _, k := range spec.MustHaveKeys {
		if m.MustHaves.Get(k).Given() {
			report.Done = append(report.Done, "Must-have given: "+spec.MustHaveLabels[k])
		}
	}
	for _, id := range newDecisions {
		report.Done = append(report.Done, "Decided for the person and recorded: "+id)
	}
	for _, k := range missing {
		report.NotDone = append(report.NotDone, "Must-have still missing, the project cannot start: "+spec.MustHaveLabels[k])
	}
	for _, k := range m.Refused {
		report.NotDone = append(report.NotDone, "The person declined to give: "+spec.MustHaveLabels[k])
	}
	for _, q := range openPoints(m.Questions) {
		report.NotDone = append(report.NotDone, "Open point for the person: "+q.Text)
	}
	if ready {
		report.Next = "The person reads the plain view and confirms"
	}
	for i, w := range m.Warnings {
		report.Findings = append(report.Findings, record.Finding{
			ID: fmt.Sprintf("plain-%d", i+1), Severity: record.Note, Rule: w.Rule, Path: DraftPrefix + "/plain.md", Message: w.Message + ": " + w.Where,
		})
	}
	reportRef, err := home.WriteReport(report)
	if err != nil {
		return Result{}, err
	}

	return resultOf(home, req, st, text, reportRef), nil
}

func failTurn(home record.Home, req string, st *state, opts Options, outcome omprpc.Outcome, started, ended time.Time, cause error) error {
	_, werr := home.WriteReport(record.RoleReport{
		Role: Role, Request: req, Step: fmt.Sprintf("turn-%d", st.Turns), Verdict: record.Blocked,
		Did:     []string{fmt.Sprintf("Read the person's words (turn %d)", st.Turns), "Ran one " + opts.harness() + " session"},
		NotDone: []string{"The session gave no accepted answer: " + cause.Error()},
		Next:    "Answer again, or fix the harness",
		Started: started, Ended: ended, Cost: costOf(opts, outcome, started, ended),
	})
	if werr != nil {
		return fmt.Errorf("%v (the role report failed too: %v)", cause, werr)
	}
	return cause
}

func costOf(opts Options, outcome omprpc.Outcome, started, ended time.Time) record.Cost {
	rm := opts.resolvedRole()
	c := record.Cost{Harness: rm.Harness, Model: rm.Model, Thinking: rm.Thinking, Seconds: ended.Sub(started).Seconds()}
	for _, u := range outcome.Usage {
		c.Tokens += u.Input + u.Output + u.CacheRead + u.CacheWrite
		c.USD += u.CostUSD
		if u.Model != "" && u.Model != "unknown" {
			c.Model = u.Model
		}
	}
	norm := project.SplitAgyRoleModel(project.RoleModel{Harness: c.Harness, Model: c.Model, Thinking: c.Thinking})
	c.Model, c.Thinking = norm.Model, norm.Thinking
	return c
}

func questionKeys(qs []Question) []string {
	keys := make([]string, len(qs))
	for i, q := range qs {
		keys[i] = q.MustHave
	}
	return keys
}

func uiProgress(format string, args ...any) {
	if os.Getenv("T12_UI_PROGRESS") == "1" {
		fmt.Fprintf(os.Stdout, format+"\n", args...)
	}
}
