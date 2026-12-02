package cli

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

func TestTheTransferReportAnnotatesTheRunAmberAndRedButOnlyOnGitHub(t *testing.T) {
	at := func(frac float64) db.Transfer {
		return db.Transfer{MonthBytes: int64(frac * float64(db.NeonFreeTransferBytes)), LimitBytes: db.NeonFreeTransferBytes, Source: db.TransferFromNeon}
	}
	if got := transferReport(at(0.3), true, true, true); strings.Contains(got, "::") || !strings.Contains(got, "1.50 GB of 5.00 GB (30%), as Neon reports it.") {
		t.Errorf("30%%: %q", got)
	}
	if got := transferReport(at(0.62), true, true, true); !strings.Contains(got, "::warning title=Neon transfer at 62%") {
		t.Errorf("62%%: %q", got)
	}
	if got := transferReport(at(0.9), true, true, true); !strings.Contains(got, "::error title=Neon transfer at 90%") {
		t.Errorf("90%%: %q", got)
	}
	if got := transferReport(at(0.9), true, true, false); strings.Contains(got, "::") {
		t.Errorf("off GitHub a workflow command is noise: %q", got)
	}
	measured := at(0.1)
	measured.Source = db.TransferFromMeasured
	if got := transferReport(measured, true, false, false); !strings.Contains(got, "NEON_API_KEY") || !strings.Contains(got, "as the factory measured it") {
		t.Errorf("measured without a key: %q", got)
	}
}
