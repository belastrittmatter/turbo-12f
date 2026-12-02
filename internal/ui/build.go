package ui

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func previewPort() int {
	if n, err := strconv.Atoi(os.Getenv("T12_PREVIEW_PORT")); err == nil && n > 0 && n < 65536 {
		return n
	}
	return 8800
}

func (s *Server) bound(id string) (bool, error) {
	events, err := s.Home.Events(id)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == record.EvProjectBound }), nil
}

func (s *Server) build(w http.ResponseWriter, r *http.Request, v viewer) {
	s.writeActionResult(w, s.buildRequestLane(v, r.PathValue("id"), r.PostFormValue("lane"), r.PostFormValue("text"), false))
}

func (s *Server) startBuild(by, id, text string, observer bool) error {
	return s.startBuildLane(by, id, "", text, observer)
}

// startBuildLane starts the build; the text, when there is one, answers the part named by lane (the last one that
// stopped when lane is empty).
func (s *Server) startBuildLane(by, id, lane, text string, observer bool) error {
	if err := s.requireAI(by); err != nil {
		return err
	}
	if text == "" && !observer {
		if paused, err := orchestrator.Paused(s.Home, id); err == nil && len(paused) > 0 {
			text = orchestrator.TryAgainText
		}
	}
	if s.Cloud != nil {
		if s.actionBusy(id) {
			return errors.New("the factory is still working on the last action for this conversation; build when it has ended")
		}
		var prodName, repoSlug string
		if b, ok := s.cloudBound(id); ok {
			prodName = b.Project.Name
			repoSlug = b.GitHub
		}
		extra := map[string]string{}
		if text != "" {
			extra["answer"] = text
			if lane != "" {
				extra["lane"] = lane
			}
		}
		if observer {
			extra["by"] = "observer"
		}
		return s.Cloud.Dispatch(s.Home, runJob(id), id, "run", prodName, repoSlug, by, extra)
	}
	args := []string{"run", "--home", s.Home.Dir, "--request", id}
	if text != "" {
		args = append(args, "--answer", text)
		if lane != "" {
			args = append(args, "--lane", lane)
		}
	}
	if text != "" && observer {
		args = append(args, "--by", "observer")
	}
	err := s.start(buildSlot(id).as(by), "", actionSlot(id), args...)
	if errors.Is(err, errBlocked) {
		err = errors.New("the factory is still working on the last action for this conversation; build when it has ended")
	}
	return err
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if ok, err := s.bound(a.ID); err != nil || !ok {
		deny(w, http.StatusConflict, "the conversation has no project yet")
		return
	}
	if s.Cloud != nil {
		pv := s.previewOf(a)
		if pv.URL == "" {
			done(w, errors.New(pv.Failed))
			return
		}
		okJSON(w, fields{"url": pv.URL})
		return
	}
	if pv := s.jobs.get(previewKey); pv.running {
		if pv.note == a.Project {
			okJSON(w)
			return
		}
		done(w, fmt.Errorf("a preview of %s is running on port %d; the machine serves one project's preview at a time", pv.note, previewPort()))
		return
	}
	done(w, s.start(localSlot(previewKey).as(v.User.Email), a.Project, jobSlot{}, "preview", "--home", s.Home.Dir, "--request", a.ID, "--port", strconv.Itoa(previewPort())))
}

const previewKey = "preview"
