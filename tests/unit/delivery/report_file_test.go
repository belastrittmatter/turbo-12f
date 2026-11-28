package delivery_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/tests/support/forgecontract"
	"github.com/huyle-gradion/turbo-12f/tests/support/forgefake"
)

// The report is written through a temp file made fresh in the report's folder, so a link
// planted at a guessable name cannot send the write somewhere else.

func runInto(t *testing.T, forge forgecontract.Forge, out string) {
	t.Helper()
	c := &forgecontract.Ctx{T: t, H: newHarnessIO(t), F: forge, Dir: t.TempDir()}
	// a later --out wins over the one Run passes
	res, _ := c.Run(c.Home(nil), forgefake.Scenario{}, "--out", out)
	if res.Code != 0 {
		t.Fatalf("exit %d: %s", res.Code, res.Stderr)
	}
}

func plant(t *testing.T, victim, link string) {
	t.Helper()
	if err := os.WriteFile(victim, []byte("precious"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, link); err != nil {
		t.Fatal(err)
	}
}

func intact(t *testing.T, victim string) {
	t.Helper()
	if data, err := os.ReadFile(victim); err != nil || string(data) != "precious" {
		t.Errorf("the planted link redirected the write: %q, %v", data, err)
	}
}

func TestAPlantedLinkAtTheOldTempNameDoesNotRedirectTheReport(t *testing.T) {
	t.Parallel()
	for _, forge := range forgecontract.Forges {
		t.Run(forge.Name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			victim, out := filepath.Join(dir, "victim.txt"), filepath.Join(dir, "report.json")
			plant(t, victim, out+".tmp")
			runInto(t, forge, out)
			intact(t, victim)
			if report := forgecontract.ReadReport(t, out); report["outcome"] != "confirmed" {
				t.Errorf("report %v", report)
			}
		})
	}
}

func TestAReportPathThatIsALinkIsReplacedNotWrittenThrough(t *testing.T) {
	t.Parallel()
	for _, forge := range forgecontract.Forges {
		t.Run(forge.Name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			victim, out := filepath.Join(dir, "victim.txt"), filepath.Join(dir, "report.json")
			plant(t, victim, out)
			runInto(t, forge, out)
			intact(t, victim)
			if info, err := os.Lstat(out); err != nil || !info.Mode().IsRegular() {
				t.Errorf("the report is %v, %v; want a regular file", info, err)
			}
			if report := forgecontract.ReadReport(t, out); report["outcome"] != "confirmed" {
				t.Errorf("report %v", report)
			}
		})
	}
}

func TestTheReportFolderHoldsNothingButTheReport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	out := filepath.Join(dir, "reports", "github.json")
	runInto(t, forgecontract.Forges[0], out)
	entries, err := os.ReadDir(filepath.Dir(out))
	if err != nil || len(entries) != 1 || entries[0].Name() != "github.json" {
		t.Errorf("folder holds %v, %v", entries, err)
	}
}
