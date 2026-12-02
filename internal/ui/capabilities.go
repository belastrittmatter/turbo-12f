package ui

import (
	"errors"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
)

const (
	reasonNoAI     = "Connect agy or omp under Your connections to start a conversation."
	reasonNoGitHub = "Connect GitHub under Your connections to create the project."
	reasonGitHubIn = "Sign in with GitHub again under Your connections to create the project."
)

type capability struct {
	Allowed bool   `json:"allowed"`
	Reason  string `json:"reason,omitempty"`
}

type teamRoleView struct {
	Role   string `json:"role"`
	Reason string `json:"reason,omitempty"`
	access.Caps
}

type capabilities struct {
	StartConversation capability              `json:"startConversation"`
	CreateProject     capability              `json:"createProject"`
	Send              capability              `json:"send"`
	Teams             map[string]teamRoleView `json:"teams,omitempty"`
}

func (s *Server) withTeamRoles(c *capabilities, u access.User) *capabilities {
	st, err := s.Access.Read()
	if err != nil {
		c.Send = capability{Allowed: true}
		return c
	}
	c.Send = capability{Allowed: st.RunsSomewhere(u)}
	if !c.Send.Allowed {
		c.Send.Reason = access.CantRunReason(st.BestRole(u))
	}
	for slug, wt := range st.Workspaces {
		role := wt.Members[u.Email]
		if role == "" {
			continue
		}
		if c.Teams == nil {
			c.Teams = map[string]teamRoleView{}
		}
		view := teamRoleView{Role: role, Caps: access.CapsOf(role)}
		if !view.Run {
			view.Reason = access.CantRunReason(role)
		}
		c.Teams[slug] = view
	}
	return c
}

func (s *Server) capabilitiesOf(email string) capabilities {
	store := connections.Open(s.Home)
	// Shared factory credentials stand in for GitHub only: starting a conversation always needs the person's own agy or omp.
	shared := store.SharedFor(email)
	list, err := store.List(email)
	if err != nil {
		out := capabilities{StartConversation: capability{Reason: reasonNoAI}, CreateProject: capability{Reason: reasonNoGitHub}}
		if shared {
			out.CreateProject = capability{Allowed: true}
		}
		return out
	}
	var ai, gh, expired bool
	for _, c := range list {
		switch c.Kind {
		case connections.Agy, connections.Omp:
			ai = ai || c.Connected
		case connections.GitHub:
			gh, expired = c.Connected && !c.Reconnect, c.Reconnect
		}
	}
	gh = gh || shared
	out := capabilities{StartConversation: capability{Allowed: ai}, CreateProject: capability{Allowed: gh}}
	if !ai {
		out.StartConversation.Reason = reasonNoAI
	}
	if !gh {
		out.CreateProject.Reason = reasonNoGitHub
		if expired {
			out.CreateProject.Reason = reasonGitHubIn
		}
	}
	return out
}

func (s *Server) requireAI(email string) error {
	if c := s.capabilitiesOf(email).StartConversation; !c.Allowed {
		return conflictErr(errors.New(c.Reason))
	}
	return nil
}

func (s *Server) requireGitHub(email string) error {
	if c := s.capabilitiesOf(email).CreateProject; !c.Allowed {
		return conflictErr(errors.New(c.Reason))
	}
	return nil
}

func (s *Server) capabilitiesPtr(email string) *capabilities {
	c := s.capabilitiesOf(email)
	return &c
}
