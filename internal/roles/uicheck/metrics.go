package uicheck

import (
	"fmt"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/qc"
)

func axeFindings(s qc.Shot) []record.Finding {
	serious := s.Axe["critical"] + s.Axe["serious"]
	if serious == 0 {
		return nil
	}
	return []record.Finding{{ID: id("ui-axe", s.File), Severity: record.ShouldFix, Rule: "ui-axe", Path: s.Ref.Path, Screen: s.Screen,
		Message: fmt.Sprintf("%s at %s has %d serious or critical accessibility issue(s) (axe-core): %d critical, %d serious, %d moderate, %d minor in all.",
			s.Screen, s.Viewport, serious, s.Axe["critical"], s.Axe["serious"], s.Axe["moderate"], s.Axe["critical"]+s.Axe["serious"]+s.Axe["moderate"]+s.Axe["minor"])}}
}

func recordStats(in Input, counts map[string]int, diffSum float64, diffN int) {
	if metrics.Default() == nil {
		return
	}
	u := metrics.UIStats{Conversation: in.Request, Lane: in.Lane, At: time.Now(),
		Compared: counts["same"] + counts["predicted"] + counts["unpredicted"], Unpredicted: counts["unpredicted"]}
	if diffN > 0 {
		u.DiffRatio, u.DiffValid = diffSum/float64(diffN), true
	}
	axe := map[string]int{}
	for _, s := range in.Shots {
		if s.Unstyled {
			u.Unstyled++
		}
		if s.Overflow {
			u.Overflowing++
		}
		if s.Axe != nil {
			u.AxeRan = true
			for impact, n := range s.Axe {
				axe[impact] += n
			}
		}
	}
	u.Axe = axe
	if added, err := qc.AddedLines(in.Worktree, in.Base, "HEAD"); err == nil {
		lines := make([]metrics.AddedLine, len(added))
		for i, l := range added {
			lines[i] = metrics.AddedLine{Path: l.Path, Text: l.Text}
		}
		u.Design, u.DesignScanned = metrics.ScanDesign(lines)
	}
	metrics.RecordUI(u)
}
