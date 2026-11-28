package ui

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func (s *Server) bugbashAccess(w http.ResponseWriter, r *http.Request, v viewer) (a reqAccess, tester, invited, ok bool) {
	id := r.PathValue("id")
	if reqIDRe.MatchString(id) {
		st, err := s.Access.Read()
		if err != nil {
			s.fail(w, err)
			return a, false, false, false
		}
		invited, err = access.Tester(s.Home, st, v.User, id)
		if err != nil {
			s.fail(w, err)
			return a, false, false, false
		}
		if invited {
			product, err := access.ProductOf(s.Home, id)
			if err != nil {
				s.fail(w, err)
				return a, false, false, false
			}
			if _, granted := st.Level(v.User, product); !granted {
				return reqAccess{ID: id, Product: product}, true, true, true
			}
		}
	}
	a, ok = s.requestOf(w, r, v)
	return a, false, invited, ok
}

type stepView struct {
	N                      int    `json:"n"`
	Name                   string `json:"name"`
	Journey                int    `json:"journey"`
	JourneyName            string `json:"journeyName"`
	Story                  string `json:"story"`
	Checks                 string `json:"checks"`
	Scenario               string `json:"scenario"`
	Start                  string `json:"start"`
	Do                     string `json:"do"`
	Expect                 string `json:"expect"`
	WhenSomethingGoesWrong bool   `json:"whenSomethingGoesWrong"`
	Result                 string `json:"result"`
	Note                   string `json:"note"`
	By                     string `json:"by"`
}

type BugRow struct {
	Request  string `json:"request"`
	Title    string `json:"title"`
	Now      string `json:"now"`
	Severity string `json:"severity"`
	rank     int
}

type bugbashPage struct {
	pageBase
	jobView
	Tester  bool       `json:"tester"`
	CanTest bool       `json:"canTest"`
	NotYet  string     `json:"notYet"`
	Summary string     `json:"summary"`
	Steps   []stepView `json:"steps"`
	Backlog []BugRow   `json:"backlog"`
	Testers []string   `json:"testers"`
}

func (s *Server) bugbashPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, tester, invited, ok := s.bugbashAccess(w, r, v)
	if !ok {
		return
	}
	jb := s.jobs.get(a.ID)
	page := bugbashPage{pageBase: s.baseOf(a, r), jobView: jobView{Busy: s.actionBusy(a.ID), Failed: jb.failed}, Tester: tester, CanTest: invited || a.Acceptor,
		Steps: []stepView{}, Backlog: []BugRow{}, Testers: []string{}}
	if tester {
		page.Now, page.State = "", ""
	}
	b, err := release.BoundOf(s.Home, a.ID)
	if err != nil {
		page.NotYet = "the request is not confirmed yet, so it has no acceptance test script"
		writeJSON(w, http.StatusOK, page)
		return
	}
	change, err := spec.LoadAt(b.Repo, b.Product.Branches.Staging, b.Change)
	if err != nil {
		s.fail(w, err)
		return
	}
	events, err := s.Home.Events(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	latest := map[int]record.Event{}
	var bugIDs []string
	for _, ev := range events {
		switch ev.Type {
		case record.EvUATResult:
			n, _ := ev.Detail["step"].(float64)
			latest[int(n)] = ev
		case record.EvBugReported:
			if id, _ := ev.Detail["request"].(string); id != "" {
				bugIDs = append(bugIDs, id)
			}
		}
	}
	passed, failed := 0, 0
	for _, st := range spec.UATSteps(change) {
		row := stepView{N: st.N, Name: st.Name, Journey: st.Journey, JourneyName: st.JourneyName, Story: st.Story, Checks: st.Checks, Scenario: st.Scenario, Start: st.Start, Do: st.Do,
			Expect: st.Expect, WhenSomethingGoesWrong: st.WhenSomethingGoesWrong}
		if ev, ok := latest[st.N]; ok {
			row.Result, _ = ev.Detail["result"].(string)
			row.Note, _ = ev.Detail["note"].(string)
			row.By, _ = ev.Detail["by"].(string)
		}
		switch row.Result {
		case "pass":
			passed++
		case "fail":
			failed++
		}
		page.Steps = append(page.Steps, row)
	}
	backlog, err := s.backlog(bugIDs)
	if err != nil {
		s.fail(w, err)
		return
	}
	st, err := s.Access.Read()
	if err != nil {
		s.fail(w, err)
		return
	}
	if change.Title != "" {
		page.Title = change.Title
	}
	if backlog != nil {
		page.Backlog = backlog
	}
	page.Summary = fmt.Sprintf("%d of %d steps tried: %d pass, %d fail.", passed+failed, len(page.Steps), passed, failed)
	if testers := st.Testers[a.ID]; testers != nil {
		page.Testers = testers
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) backlog(ids []string) ([]BugRow, error) {
	var out []BugRow
	for _, id := range ids {
		status, err := s.Home.Status(id)
		if err != nil {
			return nil, err
		}
		now, err := rollup.Now(s.Home, id)
		if err != nil {
			return nil, err
		}
		row := BugRow{Request: id, Title: status.Title, Now: now, Severity: "not triaged yet", rank: 9}
		if b, err := release.BoundOf(s.Home, id); err == nil {
			change, err := spec.LoadAt(b.Repo, b.Product.Branches.Staging, b.Change)
			if err != nil {
				return nil, err
			}
			for _, cp := range change.Capabilities {
				if cp.Severity != "" {
					row.Severity = string(cp.Severity)
					if n := strings.TrimPrefix(strings.ToLower(row.Severity), "sev-"); len(n) == 1 && n[0] >= '1' && n[0] <= '4' {
						row.rank = int(n[0] - '0')
					}
					break
				}
			}
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(x, y BugRow) int { return x.rank - y.rank })
	return out, nil
}

func (s *Server) bugbashAction(verb string) handler {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		a, _, invited, ok := s.bugbashAccess(w, r, v)
		if !ok {
			return
		}
		if !invited && !a.Acceptor {
			deny(w, http.StatusForbidden, "the conversation's acceptor and the testers they invite take part in its bug bash")
			return
		}
		args := []string{"bugbash", verb, "--home", s.Home.Dir, "--request", a.ID, "--by", v.User.Email}
		note := strings.TrimSpace(r.PostFormValue("note"))
		switch verb {
		case "mark":
			result := r.PostFormValue("result")
			if result != "pass" && result != "fail" {
				deny(w, http.StatusBadRequest, "pass or fail")
				return
			}
			if result == "fail" && note == "" {
				done(w, errors.New("say what you saw for a fail"))
				return
			}
			args = append(args, "--step", r.PostFormValue("step"), "--result", result)
		case "report":
			if note == "" {
				done(w, errors.New("say what went wrong"))
				return
			}
		}
		if note != "" {
			args = append(args, "--note", note)
		}
		done(w, s.command(a.ID, args...))
	}
}

func (s *Server) inviteTester(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if !a.Acceptor {
		deny(w, http.StatusForbidden, "only the person who accepts this conversation invites testers")
		return
	}
	email := access.Normalize(r.PostFormValue("email"))
	link, err := s.Access.InviteTester(s.Home, v.User, a.ID, email)
	if err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	s.send(email, "Help test a change before it goes live", fmt.Sprintf("%s asks you to try a change on the test site and say what works. Open this link within 15 minutes to sign in:\n\n%s\n",
		v.User.Email, s.linkURL(link)))
	okJSON(w)
}
