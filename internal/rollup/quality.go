package rollup

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type Quality struct {
	Found             int
	Escaped           []Escaped
	CatchRate         float64
	BlockingQuestions int
}

type Escaped struct {
	Request, Task, Title, Severity, CauseClass string
}

func (q Quality) Render() string {
	var b strings.Builder
	if q.CatchRate >= 0 {
		fmt.Fprintf(&b, "Catch rate on this project: %.0f%% (%d bugs the factory found, %d reported by people).\n", q.CatchRate*100, q.Found, len(q.Escaped))
	} else {
		b.WriteString("Catch rate on this project: no bugs found or reported yet.\n")
	}
	for _, esc := range q.Escaped {
		fmt.Fprintf(&b, "- Reported bug %s (%s): %s", esc.Task, esc.Severity, esc.Title)
		if esc.CauseClass != "" {
			fmt.Fprintf(&b, ", got through as a %s", esc.CauseClass)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Questions asked after confirm: %d.\n", q.BlockingQuestions)
	return b.String()
}

func QualityOf(h record.Home, req string) (Quality, error) {
	reqEvents, err := h.Events(req)
	if err != nil {
		return Quality{CatchRate: -1}, err
	}
	repo := boundRepoFromEvents(reqEvents)
	byReq := map[string][]record.Event{req: reqEvents}
	if repo != "" {
		requests, err := h.Requests()
		if err != nil {
			return Quality{CatchRate: -1}, err
		}
		for _, r := range requests {
			if r == req {
				continue
			}
			events, err := h.Events(r)
			if err != nil {
				return Quality{CatchRate: -1}, err
			}
			byReq[r] = events
		}
	}
	return QualityFromEvents(h, req, repo, byReq)
}

func QualityFromEvents(h record.Home, req, repo string, byReq map[string][]record.Event) (Quality, error) {
	q := Quality{CatchRate: -1}
	for _, r := range slices.Sorted(maps.Keys(byReq)) {
		events := byReq[r]
		if r != req && (repo == "" || boundRepoFromEvents(events) != repo) {
			continue
		}
		if err := q.addEvents(h, r, events); err != nil {
			return q, err
		}
	}
	if n := q.Found + len(q.Escaped); n > 0 {
		q.CatchRate = float64(q.Found) / float64(n)
	}
	q.BlockingQuestions = blockingQuestions(byReq[req])
	return q, nil
}

func blockingQuestions(events []record.Event) int {
	asked, confirmed := map[string]bool{}, false
	for _, e := range events {
		switch e.Type {
		case record.EvConfirmed:
			confirmed = true
		case record.EvQuestion:
			if confirmed {
				text, _ := e.Detail["question"].(string)
				asked[text] = true
			}
		}
	}
	return len(asked)
}

func (q *Quality) addEvents(h record.Home, req string, events []record.Event) error {
	// A decision matters only to name the cause class of a reported bug, so the decisions are read when there is one.
	var decisions []record.Decision
	decisionsRead := false
	found := map[string]bool{}
	for _, e := range events {
		switch {
		case e.Type == orchestrator.EvSendBack && (e.Detail["kind"] == "retry-token" || e.Detail["kind"] == "fix-attempt"):
			from, _ := e.Detail["from"].(string)
			syncStaging, _ := e.Detail["sync_staging"].(bool)
			if from == orchestrator.Engineer || from == orchestrator.Analyze || (from == orchestrator.Merge && syncStaging) {
				continue
			}
			hash, _ := e.Detail["hash"].(string)
			found[e.Lane+"\x00"+hash] = true
		case e.Type == orchestrator.EvTaskAdded && e.Detail["type"] == "bug" && e.Detail["parent"] == "":
			esc := Escaped{Request: req, Task: e.Lane}
			esc.Title, _ = e.Detail["title"].(string)
			esc.Severity, _ = e.Detail["severity"].(string)
			if !decisionsRead {
				var err error
				if decisions, err = h.Decisions(req); err != nil {
					return err
				}
				decisionsRead = true
			}
			if i := slices.IndexFunc(decisions, func(d record.Decision) bool { return d.Kind == "cause-class" && d.Lane == esc.Task }); i >= 0 {
				esc.CauseClass = decisions[i].Choice
			}
			q.Escaped = append(q.Escaped, esc)
		}
	}
	q.Found += len(found)
	return nil
}

func boundRepoFromEvents(events []record.Event) string {
	repo := ""
	for _, e := range events {
		if e.Type == record.EvProjectBound {
			repo, _ = e.Detail["repo"].(string)
		}
	}
	return repo
}
