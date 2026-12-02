package ui

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

// The factory's run behind a card, in the few facts a card shows: where the conversation stands, what it says it is
// doing, what it asks of the viewer and how far its parts have got. The overview of the conversation holds the rest.
type boardRunView struct {
	// Stage is the sector the work stands in: 0 Ask, 1 Confirm, 2 Run, 3 Release, 4 released.
	Stage int `json:"stage"`
	// Words say what is happening now in plain words.
	Words   string `json:"words"`
	Running bool   `json:"running"`
	// Needs is what the viewer can do for the run now: reply, ok, build, retry or signoff. Empty when nothing is asked of them.
	Needs string `json:"needs,omitempty"`
	// Stuck: a part stopped after several tries and needs a person.
	Stuck bool `json:"stuck,omitempty"`
	// WaitPaused: it waited on a person for longer than its limit (see rollup.WaitPaused); Words say so and nothing is asked of the viewer.
	WaitPaused bool `json:"waitPaused,omitempty"`
	// Parts lists each part as idle, run, pass, ok (waiting for an OK) or fail.
	Parts []string `json:"parts"`
}

func partState(t rollup.Task) string {
	switch t.State {
	case rollup.StateBuilding, rollup.StateChecking, rollup.StateFixing, rollup.StateLiveFixes:
		return "run"
	case rollup.StateOnTest, rollup.StateLive:
		return "pass"
	case rollup.StateYourOK:
		return "ok"
	case rollup.StateStuck, rollup.StateHeldBack:
		return "fail"
	}
	return "idle"
}

// boardRuns fills the run of every card that has a conversation the viewer may see; a conversation the viewer may
// not see is not linked either. It reports false after answering the request with an error.
func (s *Server) boardRuns(w http.ResponseWriter, r *http.Request, v viewer, a boardAccess, page *boardPage) bool {
	wanted := false
	for _, col := range page.Columns {
		for _, c := range col.Cards {
			wanted = wanted || c.RequestID != ""
		}
	}
	if !wanted {
		return true
	}
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return false
	}
	var inputs []inboxInput
	for ci := range page.Columns {
		for i := range page.Columns[ci].Cards {
			card := &page.Columns[ci].Cards[i]
			if card.RequestID == "" {
				continue
			}
			e := pc.entries[card.RequestID]
			if !pc.idsSet[card.RequestID] || e == nil {
				card.RequestID = ""
				continue
			}
			if card.Column != "done" {
				inputs = append(inputs, inboxInput{
					row:       requestRow{ID: e.id, Title: e.title, Project: pc.name, Updated: e.updated},
					opener:    e.opener,
					tasks:     e.tasks,
					boundRepo: e.boundRepo,
					delivered: e.delivered,
					active:    func() bool { return s.controlOf(e.id).halted() },
				})
			}
		}
	}
	inbox := map[string]string{}
	items, paused := s.inboxSplit(a.st, v, inputs, gateInputs{})
	for _, it := range items {
		if inbox[it.Request] == "" || it.Kind == inboxPart {
			inbox[it.Request] = map[string]string{inboxPart: "ok", inboxSignOff: "signoff"}[it.Kind]
		}
	}
	for ci := range page.Columns {
		for i := range page.Columns[ci].Cards {
			card := &page.Columns[ci].Cards[i]
			e := pc.entries[card.RequestID]
			if card.RequestID == "" || e == nil || card.Column == "done" {
				continue
			}
			var asleep string
			if paused[e.id] {
				asleep = s.staleLine(pc.name, e.updated)
			} else {
				asleep = s.entryPause(pc.name, e, false, func() bool { return s.controlOf(e.id).halted() })
			}
			card.Run = s.boardRunOf(e, a, v, inbox[e.id], asleep)
			card.Mine = card.Mine || strings.EqualFold(strings.TrimPrefix(e.opener, "person:"), v.User.Email)
		}
	}
	return true
}

func (s *Server) boardRunOf(e *homeReqEntry, a boardAccess, v viewer, asked, asleep string) *boardRunView {
	run := &boardRunView{Words: strings.TrimSpace(e.now), Parts: []string{}}
	building := s.buildBusy(e.id)
	run.Running = building || s.actionBusy(e.id)
	ready, waitingOK := 0, 0
	for _, t := range e.tasks {
		st := partState(t)
		run.Parts = append(run.Parts, st)
		switch st {
		case "pass":
			ready++
		case "ok":
			waitingOK++
		case "fail":
			if t.State == rollup.StateStuck {
				run.Stuck = true
			}
		}
	}
	// The sectors follow the conversation's overview: a stopped part keeps the run in Run however far the rest has got.
	confirmed := e.state != "asking" || len(e.tasks) > 0
	switch {
	case !confirmed:
		run.Stage = 0
	case e.delivered && !run.Stuck:
		run.Stage = 4
	case len(e.tasks) > 0 && ready == len(e.tasks) && !run.Stuck:
		run.Stage = 3
	default:
		run.Stage = 2
	}
	if asleep != "" && !run.Running {
		run.WaitPaused, run.Stuck, run.Words = true, false, asleep
		return run
	}
	switch {
	case asked != "":
		run.Needs = asked
	case run.Running:
	case run.Stuck && a.canEdit:
		run.Needs = "retry"
	case run.Stage == 0 && (a.canEdit || strings.EqualFold(strings.TrimPrefix(e.opener, "person:"), v.User.Email)):
		run.Needs = "reply"
	case run.Stage == 2 && a.canEdit && e.boundRepo != "" && waitingOK == 0 && !run.Stuck:
		run.Needs = "build"
	}
	if run.Words == "" || access.ViewOf(a.role) == access.ViewClient {
		run.Words = clientWords(run, ready, len(e.tasks))
	}
	return run
}

// clientWords say where a run stands to someone who asked for the work and does not run it: nothing of the factory's
// own vocabulary and nothing that asks them to do what only the team can.
func clientWords(run *boardRunView, ready, total int) string {
	switch {
	case run.Stuck:
		return "The team is looking into a problem"
	case run.Stage == 0:
		return "The team is working out the details"
	case run.Stage == 3:
		return "Ready to try on the test site"
	case run.Stage >= 4:
		return "Live"
	case run.Running && total > 0:
		return fmt.Sprintf("Being built · %d of %d parts ready", ready, total)
	case run.Running:
		return "Being built"
	case total > 0 && ready < total:
		return fmt.Sprintf("In progress · %d of %d parts ready", ready, total)
	}
	return "The team is getting ready to build"
}
