package unit

import (
	"context"
	"maps"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func writeRef(t *testing.T) (record.Home, evidence.Ref) {
	t.Helper()
	home := recordtest.New(t)
	ref, err := evidence.Write(home, "demo-1", "red.txt", []byte("FAIL: test_x\n"))
	if err != nil {
		t.Fatal(err)
	}
	return home, ref
}

func withPath(ref evidence.Ref, path string) evidence.Ref {
	copy := evidence.Ref{}
	maps.Copy(copy, ref)
	copy["path"] = path
	return copy
}

func withName(ref evidence.Ref, name string) evidence.Ref {
	copy := evidence.Ref{}
	maps.Copy(copy, ref)
	copy["name"] = name
	return copy
}

func wantRefused(t *testing.T, err error, fragment string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), fragment) {
		t.Errorf("got %v, want an error containing %q", err, fragment)
	}
}

func TestAGenuineRefVerifies(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if err := evidence.VerifyRef(home, "demo-1", ref); err != nil {
		t.Errorf("genuine ref refused: %v", err)
	}
	data, err := evidence.Read(home, "demo-1", ref)
	if err != nil || string(data) != "FAIL: test_x\n" {
		t.Errorf("Read = %q, %v", data, err)
	}
}

func TestAChangedByteIsCaught(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if _, err := home.WriteFile(model.RunScope("demo-1"), "red.txt", []byte("PASS: test_x\n")); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, "demo-1", ref), "evidence changed")
	_, err := evidence.Read(home, "demo-1", ref)
	wantRefused(t, err, "evidence changed")
}

func TestAMissingFileIsCaught(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if _, err := home.DB.Exec(context.Background(), `DELETE FROM files WHERE scope = $1 AND path = $2`, model.RunScope("demo-1"), "red.txt"); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, "demo-1", ref), "evidence missing")
}

func TestARefWithoutProvenanceIsRefused(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	ref["provenance"] = "worker-said-so"
	wantRefused(t, evidence.VerifyRef(home, "demo-1", ref), "missing provenance")
}

func TestARefIsFoundByScopeAndNameNotByItsPathLabel(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	if err := evidence.VerifyRef(home, "demo-1", withPath(ref, "/etc/passwd")); err != nil {
		t.Errorf("the path is a label; the stored evidence verifies by name: %v", err)
	}
	wantRefused(t, evidence.VerifyRef(home, "demo-2", ref), "evidence missing")
	if _, err := home.WriteFile(model.RunScope("demo-2"), "red.txt", []byte("PASS: test_x\n")); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, evidence.VerifyRef(home, "demo-2", ref), "evidence changed")
}

func TestARefNameThatLeavesTheEvidenceDirectoryIsRefused(t *testing.T) {
	t.Parallel()
	home, ref := writeRef(t)
	for _, name := range []string{"../red.txt", "unit/../../red.txt", "/red.txt", ".."} {
		wantRefused(t, evidence.VerifyRef(home, "demo-1", withName(ref, name)), "leaves the evidence directory")
	}
}

func TestAnEvidenceNameThatLeavesTheEvidenceDirectoryIsRefused(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	for _, name := range []string{"../escape.txt", "../../escape.txt", "unit/../../escape.txt", "..", "."} {
		_, err := evidence.Write(home, "demo-1", name, []byte("x"))
		wantRefused(t, err, "leaves the evidence directory")
	}
	var n int
	row, err := home.DB.QueryRow(context.Background(), `SELECT count(*) FROM files`)
	if err != nil || row.Scan(&n) != nil || n != 0 {
		t.Errorf("a refused name was written: %d files, %v", n, err)
	}
	ref, err := evidence.Write(home, "demo-1", "unit/red.txt", []byte("x"))
	if err != nil || ref["path"] != evidence.RefPath("demo-1", "unit/red.txt") {
		t.Errorf("a lane's unit/ subdirectory is allowed: %v, %v", ref, err)
	}
	if err := evidence.VerifyRef(home, "demo-1", ref); err != nil {
		t.Errorf("a lane's evidence verifies: %v", err)
	}
}
