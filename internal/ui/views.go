package ui

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
)

type reportPage struct {
	pageBase
	rollup.Report
}

func (s *Server) reportPage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	report, err := rollup.ReportOf(s.Home, a.ID, detailed(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, reportPage{pageBase: s.baseOf(a, r), Report: report})
}

type acceptanceRow struct {
	Lane   string   `json:"lane"`
	Task   string   `json:"task"`
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Tier   string   `json:"tier"`
	Test   string   `json:"test"`
	Code   []string `json:"code"`
	Result string   `json:"result"`
}

type acceptancePage struct {
	pageBase
	Rows []acceptanceRow `json:"rows"`
}

func (s *Server) acceptancePage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	rows, err := rollup.Acceptance(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := acceptancePage{pageBase: s.baseOf(a, r), Rows: make([]acceptanceRow, 0, len(rows))}
	for _, row := range rows {
		page.Rows = append(page.Rows, acceptanceRow{Lane: row.Lane, Task: row.Task, ID: row.ID, Name: row.Name, Tier: row.Tier,
			Test: row.Test, Code: nonNil(row.Code), Result: row.Result})
	}
	writeJSON(w, http.StatusOK, page)
}

type tracePage struct {
	pageBase
	Lanes  []rollup.LaneDigest `json:"lanes"`
	Events []rollup.EventRow   `json:"events"`
}

func (s *Server) tracePage(w http.ResponseWriter, r *http.Request, v viewer) {
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	lanes, events, err := rollup.TraceOf(s.Home, a.ID, r.URL.Query().Get("lane"), traceEvents)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := tracePage{pageBase: s.baseOf(a, r), Lanes: lanes, Events: events}
	if !page.Detailed {
		for i := range page.Lanes {
			for j := range page.Lanes[i].Steps {
				st := &page.Lanes[i].Steps[j]
				st.Findings, st.Done, st.NotDone, st.Did, st.Next = []rollup.FindingRow{}, []string{}, []string{}, "", ""
			}
		}
		page.Events = []rollup.EventRow{}
	}
	writeJSON(w, http.StatusOK, page)
}

type qualityPage struct {
	pageBase
	rollup.QualityDetail
}

func (s *Server) qualityPage(w http.ResponseWriter, r *http.Request, v viewer) {
	if !v.User.Operator {
		notFound(w)
		return
	}
	a, ok := s.requestOf(w, r, v)
	if !ok {
		return
	}
	q, err := rollup.QualityDetailOf(s.Home, a.ID)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, qualityPage{pageBase: s.baseOf(a, r), QualityDetail: q})
}

// databaseUsage is the database transfer the factory measured itself (db.Meter), against the plan's monthly allowance.
type databaseUsage struct {
	TodayBytes      int64 `json:"todayBytes"`
	MonthBytes      int64 `json:"monthBytes"`
	MonthLimitBytes int64 `json:"monthLimitBytes"`
	TodayCalls      int64 `json:"todayCalls"`
}

type scorecardPage struct {
	Days     int  `json:"days"`
	Detailed bool `json:"detailed"`
	// Database is what the Operator's Usage page shows beside the spend. It is absent until a process has saved a
	// count, and the project usage page, which anyone on the team can open, never has it.
	Database *databaseUsage `json:"database,omitempty"`
	rollup.ScoreData
}

func (s *Server) scorecardPage(w http.ResponseWriter, r *http.Request, v viewer) {
	days := 30
	if d := r.URL.Query().Get("days"); d != "" {
		if _, err := fmt.Sscanf(d, "%d", &days); err != nil || days < 1 || days > 365 {
			days = 30
		}
	}
	sc, err := rollup.ScoreDataOf(s.Home, time.Duration(days)*24*time.Hour, time.Now())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, scorecardPage{Days: days, Detailed: detailed(r), Database: s.readDatabaseUsage(), ScoreData: sc})
}

// readDatabaseUsage reads the saved transfer. The totals of the page do not depend on it, so a failure is logged and the
// page shows it as unknown.
func (s *Server) readDatabaseUsage() *databaseUsage {
	u, ok, err := db.ReadUsage(context.Background(), s.Home.DB, time.Now())
	if err != nil {
		if s.Log != nil {
			fmt.Fprintf(s.Log, "t12 ui: database usage: %v\n", err)
		}
		return nil
	}
	if !ok {
		return nil
	}
	return &databaseUsage{TodayBytes: u.TodayBytes, MonthBytes: u.MonthBytes, MonthLimitBytes: db.NeonFreeTransferBytes, TodayCalls: u.TodayCalls}
}
