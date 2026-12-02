package ui

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type boardFactory struct {
	s *Server
	v viewer
}

func (f boardFactory) Start(ctx context.Context, _ board.Actor, p board.Project, iss board.Issue) (string, error) {
	sub := turnSubmission{text: board.StartText(iss), project: p.Name}
	if iss.GitHub != nil {
		sub.text = strings.TrimSpace(iss.Title)
		sub.issues = []string{iss.GitHub.Repository + "#" + strconv.Itoa(iss.GitHub.Number)}
	}
	images, err := f.screenshots(ctx, iss.ID)
	if err != nil {
		return "", err
	}
	sub.images = images
	return f.s.startConversation(ctx, f.v, sub)
}

func (f boardFactory) screenshots(ctx context.Context, id string) ([]imginput.Input, error) {
	base := f.s.boardBase()
	if base == nil {
		return nil, nil
	}
	shots, err := base.Store.Images(ctx, id)
	if err != nil {
		return nil, err
	}
	out := make([]imginput.Input, 0, len(shots))
	for i := range shots {
		_, data, err := base.Store.ImageData(ctx, id, i)
		if err != nil {
			return nil, err
		}
		in, err := imginput.ValidateBytes(shots[i].Name, data)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, nil
}

func (f boardFactory) Steer(_ context.Context, _ board.Actor, requestID, hint string) error {
	return f.s.buildRequest(f.v, requestID, hint, false)
}

func (f boardFactory) Signals(_ context.Context, id string) (board.ConvSignals, bool, error) {
	if !reqIDRe.MatchString(id) {
		return board.ConvSignals{}, false, nil
	}
	events, err := f.s.Home.Events(id)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return board.ConvSignals{}, false, nil
		}
		return board.ConvSignals{}, false, err
	}
	if len(events) == 0 {
		return board.ConvSignals{}, false, nil
	}
	roll := rollup.OfProject(f.s.Home, []string{id})
	var row rollup.RequestSpend
	if len(roll.Requests) > 0 {
		row = roll.Requests[0]
	}
	sig := board.ConvSignals{
		Title:            row.Title,
		State:            row.State,
		Running:          f.s.buildBusy(id) || f.s.actionBusy(id),
		Confirmed:        slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvProjectBound }),
		Tasks:            roll.TasksTotal,
		TasksDone:        roll.TasksReady,
		CriteriaMet:      row.CriteriaMet,
		CriteriaTotal:    row.CriteriaTotal,
		AdvisoryFindings: row.AdvisorySlop,
	}
	for _, e := range events {
		if e.Type == kanban.EvLanePROpened {
			if url, _ := e.Detail["url"].(string); url != "" {
				sig.PRURL = url
			}
		}
	}
	return sig, true, nil
}
