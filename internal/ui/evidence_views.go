package ui

import (
	"cmp"
	"fmt"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

type questionOptionView struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Recommended bool   `json:"recommended,omitempty"`
	Chosen      bool   `json:"chosen,omitempty"`
}

// questionEntry is one question the factory asked, with the options it offered and what became of it: answered with an
// option or in the person's own words, decided for the person, or still open.
type questionEntry struct {
	ID          string               `json:"id"`
	Asker       string               `json:"asker"`
	Lane        string               `json:"lane,omitempty"`
	Turn        int                  `json:"turn,omitempty"`
	Text        string               `json:"text"`
	Why         string               `json:"why,omitempty"`
	Options     []questionOptionView `json:"options"`
	Recommended string               `json:"recommended,omitempty"`
	Status      string               `json:"status"`
	Answer      string               `json:"answer"`
	By          string               `json:"by,omitempty"`
}

type questionsPage struct {
	pageBase
	jobView
	Questions []questionEntry `json:"questions"`
}

const decideForMeText = "Decide for me."

func normalizeAnswer(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func optionViews(labels, values, descriptions []string, recommended []bool, answer, recommendedLabel string) []questionOptionView {
	out := make([]questionOptionView, 0, len(labels))
	got := normalizeAnswer(answer)
	for i, label := range labels {
		opt := questionOptionView{Label: label}
		if i < len(descriptions) {
			opt.Description = descriptions[i]
		}
		if i < len(recommended) {
			opt.Recommended = recommended[i]
		}
		if recommendedLabel != "" && normalizeAnswer(recommendedLabel) == normalizeAnswer(label) {
			opt.Recommended = true
		}
		if got != "" {
			opt.Chosen = got == normalizeAnswer(label) || (i < len(values) && values[i] != "" && got == normalizeAnswer(values[i]))
		}
		out = append(out, opt)
	}
	return out
}

func contextQuestionEntries(msgs []rolecontext.Message) []questionEntry {
	var out []questionEntry
	for i, m := range msgs {
		if m.From != "factory" || len(m.Questions) == 0 {
			continue
		}
		var reply *rolecontext.Message
		if i+1 < len(msgs) && msgs[i+1].From == "person" {
			reply = &msgs[i+1]
		}
		for n, q := range m.Questions {
			e := questionEntry{
				ID:          cmp.Or(q.ID, fmt.Sprintf("t%d-%d", m.Turn, n+1)),
				Asker:       rolecontext.Role,
				Turn:        m.Turn,
				Text:        q.Text,
				Why:         q.Why,
				Recommended: q.Recommended,
				Status:      "open",
			}
			if reply != nil {
				found := false
				for _, ga := range reply.Answers {
					if (ga.ID != "" && ga.ID == q.ID) || normalizeAnswer(ga.Question) == normalizeAnswer(q.Text) {
						e.Answer, found = ga.Answer, true
						break
					}
				}
				switch {
				case found && strings.TrimSpace(e.Answer) == decideForMeText, !found && strings.TrimSpace(reply.Text) == decideForMeText:
					e.Status, e.Answer, e.By = "decided", "", "factory"
				case found:
					e.Status = "answered"
				default:
					e.Status, e.Answer = "replied", strings.TrimSpace(reply.Text)
				}
			}
			labels, values, descs := make([]string, 0, len(q.Options)), make([]string, 0, len(q.Options)), make([]string, 0, len(q.Options))
			recs := make([]bool, 0, len(q.Options))
			for _, o := range q.Options {
				labels, values, descs, recs = append(labels, o.Label), append(values, o.Value), append(descs, o.Description), append(recs, o.Recommended)
			}
			e.Options = optionViews(labels, values, descs, recs, e.Answer, q.Recommended)
			out = append(out, e)
		}
	}
	return out
}

func detailText(d map[string]any, key string) string {
	s, _ := d[key].(string)
	return strings.TrimSpace(s)
}

func laneQuestionEntries(events []record.Event) []questionEntry {
	var out []questionEntry
	for i, ev := range events {
		if ev.Type != record.EvQuestion || ev.Lane == "" {
			continue
		}
		e := questionEntry{
			ID:          fmt.Sprintf("e%d", ev.Seq),
			Asker:       ev.Role,
			Lane:        ev.Lane,
			Text:        detailText(ev.Detail, "question"),
			Recommended: detailText(ev.Detail, "recommended"),
			Status:      "open",
		}
		var labels, descs []string
		if raw, ok := ev.Detail["options"].([]any); ok {
			for _, o := range raw {
				switch o := o.(type) {
				case string:
					labels, descs = append(labels, o), append(descs, "")
				case map[string]any:
					labels, descs = append(labels, detailText(o, "label")), append(descs, detailText(o, "description"))
				}
			}
		}
		for _, next := range events[i+1:] {
			if next.Lane != ev.Lane {
				continue
			}
			if next.Type == record.EvQuestion {
				break
			}
			if next.Type != record.EvAnswer {
				continue
			}
			e.Answer, e.By = detailText(next.Detail, "text"), detailText(next.Detail, "by")
			e.Status = "answered"
			if e.By == "factory" {
				e.Status = "decided"
			}
			break
		}
		e.Options = optionViews(labels, nil, descs, nil, e.Answer, e.Recommended)
		out = append(out, e)
	}
	return out
}

func (s *Server) questionsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	c, err := rolecontext.View(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	events, err := s.Home.Events(a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := questionsPage{
		pageBase:  s.baseOf(a, r),
		jobView:   jobView{Busy: s.actionBusy(a.ID), Failed: s.cloudJob(a.ID).failed},
		Questions: append(contextQuestionEntries(c.Messages), laneQuestionEntries(events)...),
	}
	page.Questions = nonNil(page.Questions)
	writeJSON(w, http.StatusOK, page)
}
