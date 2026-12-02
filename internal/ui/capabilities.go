package ui

import (
	"errors"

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

type capabilities struct {
	StartConversation capability `json:"startConversation"`
	CreateProject     capability `json:"createProject"`
}

func (s *Server) capabilitiesOf(email string) capabilities {
	store := connections.Open(s.Home)
	if store.SharedFor(email) {
		return capabilities{StartConversation: capability{Allowed: true}, CreateProject: capability{Allowed: true}}
	}
	list, err := store.List(email)
	if err != nil {
		return capabilities{StartConversation: capability{Reason: reasonNoAI}, CreateProject: capability{Reason: reasonNoGitHub}}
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
