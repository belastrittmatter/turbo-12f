package ui

import (
	"fmt"
	"net/http"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

const convTitleRunes = 120

func (s *Server) readConvMeta(id string) uistate.ConvMeta {
	m, err := s.state().Meta(s.ctx(), id)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: conversation %s: %v\n", id, err)
	}
	return m
}

func (s *Server) renameRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if !a.Caps.Notes {
		deny(w, http.StatusForbidden, a.cannot("rename the conversation", "Developer"))
		return
	}
	title := plainLine(r.PostFormValue("title"), convTitleRunes)
	if err := s.state().SetTitle(s.ctx(), a.ID, title); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w)
}

func (s *Server) pinRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if !a.Caps.Notes {
		deny(w, http.StatusForbidden, a.cannot("pin the conversation", "Developer"))
		return
	}
	pinned := r.PostFormValue("pinned") != "0"
	if err := s.state().SetPinned(s.ctx(), a.ID, pinned); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w)
}

func (s *Server) archiveRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if !a.Caps.Notes {
		deny(w, http.StatusForbidden, a.cannot("archive the conversation", "Developer"))
		return
	}
	archived := r.PostFormValue("archived") != "0"
	if archived && (s.actionBusy(a.ID) || s.buildBusy(a.ID)) {
		deny(w, http.StatusConflict, "the factory is working on this conversation; stop it before archiving")
		return
	}
	if err := s.state().SetArchived(s.ctx(), a.ID, archived); err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w)
}

func (s *Server) deleteRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if !a.Caps.Run {
		deny(w, http.StatusForbidden, a.cannot("delete the conversation", "Developer"))
		return
	}
	if s.actionBusy(a.ID) || s.buildBusy(a.ID) {
		deny(w, http.StatusConflict, "the factory is working on this conversation; stop it before deleting")
		return
	}
	if entry, found := s.loadHomeReq(a.ID); found && entry.delivered {
		deny(w, http.StatusConflict, "a released conversation is part of the project's history; archive it instead")
		return
	}
	if err := s.Home.DeleteRequest(a.ID); err != nil {
		s.fail(w, err)
		return
	}
	_ = os.RemoveAll(s.Home.RequestDir(a.ID))
	s.homeCache.deleteRequest(s.Home.Dir, a.ID)
	okJSON(w)
}
