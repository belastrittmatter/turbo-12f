package ui

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type flowGraphPage struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Detailed bool   `json:"detailed"`
	controlView
	rollup.FlowGraph
}

type streamFingerprint struct {
	size    int64
	mtime   int64
	working bool
	job     string
	action  string
	paused  bool
	stopped bool
}

func (s *Server) flowTitle(id string) string {
	status, err := s.Home.Status(id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: request %s: %v\n", id, err)
		return ""
	}
	return s.title(id, status.Title)
}

func (s *Server) flowGraphOf(a reqAccess, r *http.Request) (flowGraphPage, error) {
	det := detailed(r)
	g, err := rollup.GraphOf(s.Home, a.ID, det)
	if err != nil {
		return flowGraphPage{}, err
	}
	ctrl := s.controlOf(a.ID)
	rollup.ApplyLiveJob(&g, ctrl.Working, ctrl.Job)
	rollup.ApplyLiveAction(&g, s.activeActionOf(a.ID))
	return flowGraphPage{
		ID:          a.ID,
		Title:       s.flowTitle(a.ID),
		Detailed:    det,
		controlView: ctrl,
		FlowGraph:   g,
	}, nil
}

func (s *Server) graphPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	page, err := s.flowGraphOf(a, r)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) streamFingerprint(id string) streamFingerprint {
	ctrl := s.controlOf(id)
	fp := streamFingerprint{
		working: ctrl.Working,
		job:     ctrl.Job,
		action:  s.activeActionOf(id),
		paused:  ctrl.Paused != nil,
		stopped: ctrl.Stopped != nil,
	}
	if size, modNano, ok := s.Home.EventsStat(id); ok {
		fp.size = size
		fp.mtime = modNano
	}
	return fp
}

func writeSSE(w http.ResponseWriter, rc *http.ResponseController, frame string) error {
	_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if _, err := fmt.Fprint(w, frame); err != nil {
		return err
	}
	if err := rc.Flush(); err != nil {
		return err
	}
	_ = rc.SetWriteDeadline(time.Time{})
	return nil
}

func (s *Server) graphStream(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	last := s.streamFingerprint(a.ID)
	page, err := s.flowGraphOf(a, r)
	if err != nil {
		s.fail(w, err)
		return
	}
	data, err := json.Marshal(page)
	if err != nil {
		s.fail(w, err)
		return
	}

	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-store")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	if s.Cloud != nil {
		h.Set("X-T12-Cloud-Mode", "1")
	}

	rc := http.NewResponseController(w)
	first := "event: graph\ndata: " + string(data) + "\n\n"
	if s.Cloud != nil {
		// The cloud answers one graph and closes: a browser's EventSource would reconnect every few seconds,
		// forever and in hidden tabs too, keeping the database awake. The page polls instead while it is in use.
		first = "retry: 3600000\n" + first
	}
	if err := writeSSE(w, rc, first); err != nil {
		return
	}
	if s.Cloud != nil {
		return
	}

	interval := s.StreamInterval
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	done := s.done()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case <-tick.C:
			fresh, ok := s.recheckViewer(v.Session, a.ID)
			if !ok {
				return
			}
			cur := s.streamFingerprint(a.ID)
			if cur == last {
				continue
			}
			last = cur
			next, err := s.flowGraphOf(fresh, r)
			if err != nil {
				return
			}
			payload, err := json.Marshal(next)
			if err != nil {
				return
			}
			if _, ok := s.recheckViewer(v.Session, a.ID); !ok {
				return
			}
			if err := writeSSE(w, rc, "event: graph\ndata: "+string(payload)+"\n\n"); err != nil {
				return
			}
		case <-keepalive.C:
			if _, ok := s.recheckViewer(v.Session, a.ID); !ok {
				return
			}
			if err := writeSSE(w, rc, ": keepalive\n\n"); err != nil {
				return
			}
		}
	}
}
