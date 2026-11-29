package ui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// convMeta is what a person decides about a conversation without touching the factory's record: a title of their own,
// a pin that lifts it to the top of its list, and an archive flag that tucks it away. It lives next to the
// conversation's record, so it travels and disappears with it.
type convMeta struct {
	Title    string `json:"title,omitempty"`
	Pinned   bool   `json:"pinned,omitempty"`
	Archived bool   `json:"archived,omitempty"`
}

const (
	convMetaFile   = "ui-meta.json"
	convTitleRunes = 120
)

var convMetaMu sync.Mutex

func (s *Server) convMetaPath(id string) string {
	return filepath.Join(s.Home.RequestDir(id), convMetaFile)
}

func (s *Server) readConvMeta(id string) convMeta {
	data, err := os.ReadFile(s.convMetaPath(id))
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(s.Log, "t12 ui: conversation %s: %v\n", id, err)
		}
		return convMeta{}
	}
	var m convMeta
	if err := json.Unmarshal(data, &m); err != nil {
		fmt.Fprintf(s.Log, "t12 ui: conversation %s: %s: %v\n", id, convMetaFile, err)
		return convMeta{}
	}
	return m
}

func (s *Server) updateConvMeta(id string, change func(*convMeta)) error {
	convMetaMu.Lock()
	defer convMetaMu.Unlock()
	m := s.readConvMeta(id)
	change(&m)
	path := s.convMetaPath(id)
	if m == (convMeta{}) {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func (s *Server) renameRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	if !a.Editor {
		deny(w, http.StatusForbidden, "only an Editor renames the conversation")
		return
	}
	title := plainLine(r.PostFormValue("title"), convTitleRunes)
	if err := s.updateConvMeta(a.ID, func(m *convMeta) { m.Title = title }); err != nil {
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
	if !a.Editor {
		deny(w, http.StatusForbidden, "only an Editor pins the conversation")
		return
	}
	pinned := r.PostFormValue("pinned") != "0"
	if err := s.updateConvMeta(a.ID, func(m *convMeta) { m.Pinned = pinned }); err != nil {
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
	if !a.Editor {
		deny(w, http.StatusForbidden, "only an Editor archives the conversation")
		return
	}
	archived := r.PostFormValue("archived") != "0"
	if archived && (s.actionBusy(a.ID) || s.buildBusy(a.ID)) {
		deny(w, http.StatusConflict, "the factory is working on this conversation; stop it before archiving")
		return
	}
	if err := s.updateConvMeta(a.ID, func(m *convMeta) { m.Archived = archived }); err != nil {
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
	if !a.Run {
		deny(w, http.StatusForbidden, "only the person who accepts this conversation, or an Operator, deletes it")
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
	convMetaMu.Lock()
	err := os.RemoveAll(s.Home.RequestDir(a.ID))
	convMetaMu.Unlock()
	if err != nil {
		s.fail(w, err)
		return
	}
	s.homeCache.deleteRequest(s.Home.Dir, a.ID)
	okJSON(w)
}
