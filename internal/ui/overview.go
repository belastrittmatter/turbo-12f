package ui

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

type previewView struct {
	Running bool   `json:"running"`
	URL     string `json:"url"`
	Other   string `json:"other"`
	Failed  string `json:"failed"`
}

func (s *Server) previewOf(a reqAccess) previewView {
	if s.Cloud != nil {
		if b, ok := s.cloudBound(a.ID); ok && b.GitHub != "" {
			return previewView{URL: "https://github.com/" + b.GitHub}
		}
	}
	return s.previewOfProject(a.Project)
}

func (s *Server) previewOfProject(projectName string) previewView {
	if s.Cloud != nil {
		return s.cloudPreviewView(projectName)
	}
	pv := s.jobs.get(previewKey)
	out := previewView{Running: pv.running && pv.note == projectName, URL: "http://127.0.0.1:" + strconv.Itoa(previewPort())}
	if pv.running && pv.note != projectName {
		out.Other = pv.note
	} else if !pv.running && pv.note == projectName {
		out.Failed = pv.failed
	}
	return out
}

func (s *Server) jobOf(a reqAccess) (jobView, bool) {
	building := s.buildBusy(a.ID)
	failed, lines := s.latestFailureDetail(a.ID)
	return jobView{Busy: building || s.actionBusy(a.ID), Failed: failed, FailedLines: lines}, building
}

func (s *Server) latestFailureDetail(id string) (string, []string) {
	run, act := s.cloudJob(runJob(id)), s.cloudJob(id)
	if run.startedAt >= act.startedAt {
		return run.failed, run.failureLines()
	}
	return act.failed, act.failureLines()
}

func (s *Server) latestFailure(id string) string {
	msg, _ := s.latestFailureDetail(id)
	return msg
}

func (s *Server) jobViewOf(id string) jobView {
	failed, lines := s.latestFailureDetail(id)
	return jobView{Busy: s.actionBusy(id), Failed: failed, FailedLines: lines}
}

type progressPage struct {
	pageBase
	jobView
	rollup.Progress
	Bound    bool        `json:"bound"`
	Building bool        `json:"building"`
	Preview  previewView `json:"preview"`
}

func (s *Server) requestPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	prog, err := s.progressOf(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	bound, err := s.bound(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	job, building := s.jobOf(a)
	writeJSON(w, http.StatusOK, progressPage{pageBase: s.baseOf(a, r), jobView: job, Progress: prog, Bound: bound, Building: building, Preview: s.previewOf(a)})
}

type bugbashTally struct {
	Tried int `json:"tried"`
	Total int `json:"total"`
	Pass  int `json:"pass"`
	Fail  int `json:"fail"`
	Bugs  int `json:"bugs"`
}

type releaseState struct {
	State    string   `json:"state"`
	Standing string   `json:"standing"`
	Reasons  []string `json:"reasons"`
}

type decisionTally struct {
	Total  int `json:"total"`
	Chosen int `json:"chosen"`
}

type qualityGlance struct {
	CatchRate *float64 `json:"catchRate"`
	Found     int      `json:"found"`
	Escaped   int      `json:"escaped"`
	Questions int      `json:"questions"`
}

type overviewPage struct {
	pageBase
	jobView
	Steps        []string              `json:"steps"`
	Owners       map[string]string     `json:"owners,omitempty"`
	Lanes        []rollup.Lane         `json:"lanes"`
	Spend        rollup.Spend          `json:"spend"`
	Roles        []rollup.RoleCost     `json:"roles"`
	Models       []rollup.ModelUse     `json:"models"`
	ExtraTries   int                   `json:"extraTries"`
	OpenFindings []rollup.OpenFinding  `json:"openFindings"`
	Recent       []rollup.EventRow     `json:"recent"`
	BugBash      *bugbashTally         `json:"bugbash"`
	Release      releaseState          `json:"release"`
	Decisions    decisionTally         `json:"decisions"`
	Quality      qualityGlance         `json:"quality"`
	Outcomes     rollup.OutcomeSummary `json:"outcomes"`
	Authorship   string                `json:"authorship"`
	Warnings     []string              `json:"warnings"`
	AdvisorySlop []rollup.FocusItem    `json:"advisorySlop"`
	Bound        bool                  `json:"bound"`
	Building     bool                  `json:"building"`
	Preview      previewView           `json:"preview"`
	CostSource   string                `json:"costSource"`
}

func (s *Server) overviewPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	prog, err := s.progressOf(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	events, err := s.Home.Events(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	bound, err := s.bound(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	q, err := s.qualityOf(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	job, building := s.jobOf(a)
	brief, err := s.briefOf(a.ID, q)
	if err != nil {
		s.fail(w, err)
		return
	}
	if brief.Slop == nil {
		brief.Slop = []rollup.FocusItem{}
	}
	page := overviewPage{pageBase: s.baseOf(a, r), jobView: job, Steps: prog.Steps, Owners: prog.Owners, Lanes: prog.Lanes, Spend: prog.Spend, Roles: prog.Roles, Models: prog.Models, ExtraTries: prog.ExtraTries,
		OpenFindings: prog.OpenFindings, Recent: prog.Recent, Release: s.releaseStateOf(a.ID, events), Bound: bound, Building: building, Preview: s.previewOf(a),
		Quality:      qualityGlance{Found: q.Found, Escaped: len(q.Escaped), Questions: q.BlockingQuestions},
		Outcomes:     brief.Outcomes,
		Authorship:   brief.Authorship,
		Warnings:     brief.Warnings,
		AdvisorySlop: brief.Slop}
	if q.CatchRate >= 0 {
		rate := q.CatchRate
		page.Quality.CatchRate = &rate
	}
	page.Decisions = decisionsOf(events)
	if change, _, err := s.loadBoundChange(a.ID); err == nil {
		pass, fail, bugs := rollup.BugBashTally(events)
		page.BugBash = &bugbashTally{Tried: pass + fail, Total: len(spec.UATSteps(change)), Pass: pass, Fail: fail, Bugs: bugs}
	}
	page.Spend, page.CostSource = withPricedCost(page.Spend, s.pricedSpend([]string{a.ID}), a.ID)
	writeJSON(w, http.StatusOK, page)
}

func decisionsOf(events []record.Event) decisionTally {
	var t decisionTally
	for _, e := range events {
		if e.Type != record.EvDecision {
			continue
		}
		if ref, ok := e.Detail["ref"].(map[string]any); !ok || ref["path"] == "" || ref["path"] == nil {
			continue
		}
		t.Total++
		if forYou, _ := e.Detail["decided_for_you"].(bool); forYou {
			t.Chosen++
		}
	}
	return t
}

func (s *Server) releaseStateOf(id string, events []record.Event) releaseState {
	out := releaseState{State: "none", Reasons: []string{}}
	for _, e := range events {
		if e.Type == record.EvDelivered {
			out.State = "delivered"
		}
	}
	g, _, _, err := s.gateOf(context.Background(), id)
	if err != nil {
		return out
	}
	out.Standing = g.States[id]
	if g.Reasons != nil {
		out.Reasons = g.Reasons
	}
	if out.State != "delivered" {
		out.State = "red"
		if g.Green {
			out.State = "green"
		}
	}
	return out
}

const traceEvents = 1000

type settingsPage struct {
	pageBase
	jobView
	Opener           string      `json:"opener"`
	Created          int64       `json:"created"`
	Repo             string      `json:"repo"`
	Bound            bool        `json:"bound"`
	Building         bool        `json:"building"`
	Preview          previewView `json:"preview"`
	Testers          []string    `json:"testers"`
	CanBuild         bool        `json:"canBuild"`
	CanPreview       bool        `json:"canPreview"`
	CanInviteTesters bool        `json:"canInviteTesters"`
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	events, err := s.Home.Events(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	opener, err := access.Opener(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	job, building := s.jobOf(a)
	page := settingsPage{pageBase: s.baseOf(a, r), jobView: job, Opener: strings.TrimPrefix(opener, "person:"), Building: building, Preview: s.previewOf(a),
		Testers: nonNil(st.Testers[a.ID])}
	if len(events) > 0 {
		page.Created = int64(events[0].TS)
	}
	for _, e := range events {
		if e.Type == record.EvProjectBound {
			page.Bound = true
			page.Repo, _ = e.Detail["repo"].(string)
		}
	}
	page.CanBuild, page.CanPreview, page.CanInviteTesters = a.Caps.Run && page.Bound, page.Bound, a.Caps.Answer
	writeJSON(w, http.StatusOK, page)
}
