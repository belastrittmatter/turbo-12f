package ui

import (
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

func (s *Server) hostingOf(v viewer) (cloudflare, vercel bool) {
	list, err := connections.Open(s.Home).List(v.User.Email)
	if err != nil {
		return false, false
	}
	for _, st := range list {
		switch st.Kind {
		case connections.Cloudflare:
			cloudflare = st.Connected
		case connections.Vercel:
			vercel = st.Connected
		}
	}
	return cloudflare, vercel
}

func (s *Server) productionNote(v viewer) string {
	cf, vc := s.hostingOf(v)
	return devops.ProductionLineFor(cf, vc)
}
