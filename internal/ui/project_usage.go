package ui

import (
	"fmt"
	"net/http"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

func (s *Server) projectUsagePage(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	days := 30
	if d := r.URL.Query().Get("days"); d != "" {
		if _, err := fmt.Sscanf(d, "%d", &days); err != nil || days < 1 || days > 365 {
			days = 30
		}
	}
	sc, err := rollup.ScoreDataFor(s.Home, time.Duration(days)*24*time.Hour, time.Now(), pc.idsSet)
	if err != nil {
		s.fail(w, err)
		return
	}
	sc.Proposals = []rollup.ProposalRow{}
	sc.ProposalErrors = []string{}
	writeJSON(w, http.StatusOK, scorecardPage{Days: days, Detailed: detailed(r), ScoreData: sc})
}
