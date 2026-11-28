package ui

import (
	"errors"
	"net/http"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
)

const recentApprovals = 20

type pendingApproval struct {
	approvals.Approval
	CanDecide bool `json:"canDecide"`
}

type approvalsPage struct {
	Pending []pendingApproval    `json:"pending"`
	Recent  []approvals.Approval `json:"recent"`
}

type approvalRight int

const (
	approvalHidden approvalRight = iota
	approvalVisible
	approvalDecidable
)

func (s *Server) approvalRights(v viewer) func(approvals.Approval) (approvalRight, error) {
	known := map[string]approvalRight{}
	return func(a approvals.Approval) (approvalRight, error) {
		if right, ok := known[a.Request]; ok {
			return right, nil
		}
		right, err := s.approvalRight(a.Request, v)
		if err != nil {
			return approvalHidden, err
		}
		known[a.Request] = right
		return right, nil
	}
}

func (s *Server) approvalRight(request string, v viewer) (approvalRight, error) {
	if v.User.Operator {
		return approvalDecidable, nil
	}
	if request == "" {
		return approvalHidden, nil
	}
	a, err := s.accessTo(request, v)
	switch {
	case errors.Is(err, errNoRequest):
		return approvalHidden, nil
	case err != nil:
		return approvalHidden, err
	case a.Acceptor:
		return approvalDecidable, nil
	default:
		return approvalVisible, nil
	}
}

func (s *Server) approvalsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	pending, err := approvals.Pending(s.Home.Dir)
	if err != nil {
		s.fail(w, err)
		return
	}
	rightOf := s.approvalRights(v)
	shownPending := []pendingApproval{}
	for _, a := range pending {
		right, err := rightOf(a)
		if err != nil {
			s.fail(w, err)
			return
		}
		if right != approvalHidden {
			shownPending = append(shownPending, pendingApproval{a, right == approvalDecidable})
		}
	}
	recent, err := approvals.Recent(s.Home.Dir, recentApprovals, func(a approvals.Approval) (bool, error) {
		right, err := rightOf(a)
		return right != approvalHidden, err
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, approvalsPage{Pending: shownPending, Recent: nonNil(recent)})
}

func (s *Server) decideApproval(w http.ResponseWriter, r *http.Request, v viewer) {
	a, err := approvals.Get(s.Home.Dir, r.PathValue("id"))
	if errors.Is(err, approvals.ErrUnknown) {
		notFound(w)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	right, err := s.approvalRight(a.Request, v)
	if err != nil {
		s.fail(w, err)
		return
	}
	switch right {
	case approvalHidden:
		notFound(w)
		return
	case approvalVisible:
		deny(w, http.StatusForbidden, "only the person who accepts this conversation, or an Operator, approves its commands")
		return
	}
	verdict, ok := approvals.ParseVerdict(r.PostFormValue("decision"))
	if !ok {
		deny(w, http.StatusBadRequest, "decide allow or deny")
		return
	}
	err = approvals.Decide(s.Home.Dir, a.ID, approvals.Decision{Decision: verdict, By: v.User.Email, Reason: strings.TrimSpace(r.PostFormValue("reason"))})
	if errors.Is(err, approvals.ErrDecided) || errors.Is(err, approvals.ErrEnded) {
		deny(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	okJSON(w)
}
