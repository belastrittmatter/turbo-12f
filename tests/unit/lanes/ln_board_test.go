package lanes

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// A run the analyzer has fanned out, written to a state home the way the factory saves it, is
// read by `board` as one row for the run and one per lane.
func TestTheBoardHasARowPerLane(t *testing.T) {
	t.Parallel()
	sim := lnStart(t)
	home := t.TempDir()
	if err := store.SaveJSON(filepath.Join(home, "config.json"), map[string]any{"repo": "/work/product", "trunk": "main"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "runs"), 0o700); err != nil {
		t.Fatal(err)
	}
	sim.Run["version"] = model.Version
	if err := model.SaveRun(home, sim.Run); err != nil {
		t.Fatal(err)
	}
	for _, unit := range sim.Units() {
		if err := model.SaveLane(home, "demo-1", sim.Lane(unit)); err != nil {
			t.Fatal(err)
		}
	}
	var out, errOut bytes.Buffer
	if code := cli.Main([]string{"board", "--home", home, "--json"}, &out, &errOut, cli.Deps{}); code != 0 {
		t.Fatalf("board exited %d: %s", code, errOut.String())
	}
	var rows []map[string]any
	if err := store.Decode(out.Bytes(), &rows); err != nil {
		t.Fatalf("board is not JSON: %v\n%s", err, out.String())
	}
	var run map[string]any
	lanes := map[string]map[string]any{}
	for _, row := range rows {
		if row["unit"] == nil {
			run = row
			continue
		}
		lanes[str(row["unit"])] = row
		if row["phase"] != "tdd" {
			t.Errorf("lane %v is in phase %v", row["unit"], row["phase"])
		}
	}
	if run == nil || run["next"] != "lanes: in flight" || model.Int(run["max_lanes"]) != 3 || run["phase"] != "tdd" {
		t.Fatalf("run row = %v", run)
	}
	if len(lanes) != 3 || lanes["U1"] == nil || lanes["U2"] == nil || lanes["U3"] == nil {
		t.Fatalf("lane rows %v", lanes)
	}
	if lanes["U1"]["next"] != "red: red" || lanes["U1"]["waiting"] != nil {
		t.Errorf("U1 = %v", lanes["U1"])
	}
	if lanes["U3"]["next"] != "waiting: after U1, U2" || lanes["U3"]["waiting"] != "after U1, U2" {
		t.Errorf("U3 = %v", lanes["U3"])
	}
}
