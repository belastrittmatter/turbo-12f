package ui

import (
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

// hostingOf says which hosting accounts the viewer connected: where their releases would deploy. A connection that
// cannot be read counts as none, so a page never promises a deploy it cannot make.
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

// productionNote is what a page says about where the viewer's release goes: their own account, or a dry run that
// points to Connections.
func (s *Server) productionNote(v viewer) string {
	cf, vc := s.hostingOf(v)
	return devops.ProductionLineFor(cf, vc)
}
