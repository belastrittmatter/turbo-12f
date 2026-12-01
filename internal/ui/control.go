package ui

import (
	"errors"
	"net/http"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

type haltView struct {
	Job string `json:"job"`
	By  string `json:"by"`
	At  int64  `json:"at"`
}

type controlView struct {
	Job     string    `json:"job"`
	Working bool      `json:"working"`
	Paused  *haltView `json:"paused"`
	Stopped *haltView `json:"stopped"`
}

const haltGrace = 5 * time.Second

var errNotWorking = errors.New("the factory is not working on this conversation")

func pausable(kind string) bool { return kind == "ask" || kind == "run" }

func (s *Server) done() <-chan struct{} {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closed == nil {
		s.closed = make(chan struct{})
	}
	return s.closed
}

// Close ends every running job and returns once they are gone: they run in process groups of their own, so a
// Ctrl+C on the server does not reach them. A job still running haltGrace after SIGTERM gets SIGKILL.
func (s *Server) Close() {
	s.closeMu.Lock()
	if s.closed == nil {
		s.closed = make(chan struct{})
	}
	if !s.isClosed {
		s.isClosed = true
		close(s.closed)
	}
	s.closeMu.Unlock()
	s.stopObserver()
	s.stopBoardSync()
	s.stopDBMeter()
	s.closeSetup()
	var wg sync.WaitGroup
	s.jobs.mu.Lock()
	release := s.drain.closeLocked()
	for _, jb := range s.jobs.byID {
		if jb.running && jb.pid > 0 {
			pid, ended := jb.pid, jb.ended
			wg.Go(func() { terminate(pid, ended, haltGrace) })
		}
	}
	s.jobs.mu.Unlock()
	wg.Wait()
	s.signIns.Wait()
	if release != nil {
		release()
	}
}

func (s *Server) controlOf(id string) controlView { return s.controlWith(id, s.Home.RequestLocked) }

// controlWith is controlOf with the answer to "does a command outside this server hold the request's lock" given, so a
// page of many requests asks the database once (RequestLockProbe) instead of once per request.
func (s *Server) controlWith(id string, locked func(kind record.RequestLock, req string) bool) controlView {
	if s.Cloud != nil {
		run, act := s.cloudJob(runJob(id)), s.cloudJob(id)
		var c controlView
		for _, jb := range []job{run, act} {
			if !pausable(jb.kind) {
				continue
			}
			c.Working = c.Working || jb.running
			if jb.running && jb.paused == nil && jb.stopped == nil && c.Job == "" {
				c.Job = jb.kind
			}
			if c.Paused == nil {
				c.Paused = jb.paused
			}
			if c.Stopped == nil {
				c.Stopped = jb.stopped
			}
		}
		return c
	}
	run, act := s.jobs.get(runJob(id)), s.jobs.get(id)
	var c controlView
	for _, jb := range []job{run, act} {
		if !pausable(jb.kind) {
			continue
		}
		c.Working = c.Working || jb.running
		if jb.running && jb.paused == nil && jb.stopped == nil && c.Job == "" {
			c.Job = jb.kind
		}
		if c.Paused == nil {
			c.Paused = jb.paused
		}
		if c.Stopped == nil {
			c.Stopped = jb.stopped
		}
	}
	for _, ext := range []struct {
		active bool
		job    string
	}{
		{!run.running && locked(record.LockRun, id), "run"},
		{!act.running && locked(record.LockAsk, id), "ask"},
	} {
		if !ext.active {
			continue
		}
		c.Working = true
		if c.Paused != nil && c.Paused.Job == ext.job {
			c.Paused = nil
		}
		if c.Stopped != nil && c.Stopped.Job == ext.job {
			c.Stopped = nil
		}
	}
	return c
}

func (j *jobs) halt(key string, paused bool, by string) error {
	j.mu.Lock()
	jb := j.byID[key]
	if jb == nil || !jb.running || !pausable(jb.kind) || jb.paused != nil || jb.stopped != nil {
		j.mu.Unlock()
		return errNotWorking
	}
	h := &haltView{Job: jb.kind, By: by, At: time.Now().Unix()}
	if paused {
		jb.paused = h
	} else {
		jb.stopped = h
	}
	pid, ended := jb.pid, jb.ended
	j.mu.Unlock()
	go terminate(pid, ended, haltGrace)
	return nil
}

func terminate(pgid int, ended <-chan struct{}, grace time.Duration) {
	_ = syscall.Kill(-pgid, syscall.SIGTERM)
	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case <-ended:
	case <-timer.C:
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		return
	}
	for syscall.Kill(-pgid, 0) == nil {
		select {
		case <-timer.C:
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (s *Server) haltJob(paused bool) func(http.ResponseWriter, *http.Request, viewer) {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		a, ok := s.requestOf(w, r, v)
		if !ok {
			return
		}
		key := ""
		switch s.controlOf(a.ID).Job {
		case "run":
			if !a.Run {
				deny(w, http.StatusForbidden, "only the person who accepts this conversation, or an Operator, pauses or stops its build")
				return
			}
			key = runJob(a.ID)
		case "ask":
			if !a.Editor {
				deny(w, http.StatusForbidden, "only an Editor pauses or stops the conversation")
				return
			}
			key = a.ID
		default:
			done(w, errNotWorking)
			return
		}
		if s.Cloud != nil {
			done(w, s.Cloud.CancelJob(s.Home, key, paused, v.User.Email))
			return
		}
		done(w, s.jobs.halt(key, paused, v.User.Email))
	}
}

func (s *Server) resume(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if err := s.requireAI(v.User.Email); err != nil {
		s.writeActionResult(w, err)
		return
	}
	if s.Cloud != nil {
		if run := s.cloudJob(runJob(a.ID)); run.paused != nil {
			if !a.Run {
				deny(w, http.StatusForbidden, "only the person who accepts this conversation, or an Operator, resumes its build")
				return
			}
			done(w, s.startBuild(v.User.Email, a.ID, "", false))
			return
		}
		c, err := rolecontext.View(s.Home, a.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		if c.Pending {
			if !a.Editor {
				deny(w, http.StatusForbidden, "only an Editor resumes the conversation")
				return
			}
			done(w, s.Cloud.RunAsk(s.Home, CloudAskInput{RequestID: a.ID, First: false, By: v.User.Email}))
			return
		}
		done(w, errors.New("nothing is paused on this conversation"))
		return
	}
	if run := s.jobs.get(runJob(a.ID)); run.paused != nil {
		if !a.Run {
			deny(w, http.StatusForbidden, "only the person who accepts this conversation, or an Operator, resumes its build")
			return
		}
		done(w, s.startBuild(v.User.Email, a.ID, "", false))
		return
	}
	jb := s.jobs.get(a.ID)
	interrupted := false
	if jb.paused == nil && jb.stopped == nil && !s.actionBusy(a.ID) {
		c, err := rolecontext.View(s.Home, a.ID)
		if err != nil {
			s.fail(w, err)
			return
		}
		interrupted = c.Pending
	}
	if jb.paused != nil || interrupted {
		if !a.Editor {
			deny(w, http.StatusForbidden, "only an Editor resumes the conversation")
			return
		}
		done(w, s.command(v.User.Email, a.ID, "ask", "--home", s.Home.Dir, "--request", a.ID, "--resume"))
		return
	}
	done(w, errors.New("nothing is paused on this conversation"))
}
