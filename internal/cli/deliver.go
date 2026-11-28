package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/delivery"
	"github.com/huyle-gradion/turbo-12f/internal/evidence"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// cmdDeliver records an adapter's delivery report as evidence. The core never touches the
// network: the adapter did the remote work and wrote the report; this command checks the
// report's shape, pins it to the reviewed head, and enforces the uncertain block.
func cmdDeliver(e env, set *flag.FlagSet, args []string) error {
	adapter := set.String("adapter", "", "github, gitlab, bitbucket or asana")
	report := set.String("report", "", "adapter report JSON (outcome, head, ref)")
	resolves := set.Bool("resolves", false, "this report is the read-back that resolves an uncertain outcome")
	return runCommand(e, set, args, []string{"adapter", "report"}, func(host stepHost) error {
		return deliver(host, *adapter, *report, *resolves)
	})
}

func deliver(host stepHost, adapter, reportPath string, resolves bool) error {
	run, home := host.run, host.home
	if !slices.Contains(delivery.Adapters, adapter) {
		return fmt.Errorf("unknown adapter %s; adapters are %s", profile.Repr(adapter), profile.Repr(model.Anys(delivery.Adapters)))
	}
	if err := delivery.CheckAllowed(run, adapter, resolves); err != nil {
		return err
	}
	if err := verifyChainOrError(home, run); err != nil {
		return err
	}
	if err := checkWorktree(host.env, run); err != nil {
		return err
	}
	head, err := host.Trees(model.Str(run["worktree"])).Head()
	if err != nil {
		return err
	}
	if head != candidateCommit(run) {
		return errors.New("refusing deliver: HEAD moved since the final step")
	}
	path, err := filepath.Abs(reportPath)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("delivery report not found: %s", reportPath)
	}
	var parsed any
	if err := store.Decode(data, &parsed); err != nil {
		return fmt.Errorf("delivery report is not valid JSON: %v", err)
	}
	report, ok := parsed.(map[string]any)
	if !ok {
		return errors.New("delivery report must be a JSON object")
	}
	if report["adapter"] != adapter {
		return fmt.Errorf("delivery report is for adapter %s, not %s", profile.Repr(report["adapter"]), profile.Repr(adapter))
	}
	if id := report["task_id"]; id != nil && id != model.TaskID(run) {
		return fmt.Errorf("delivery report is for task %s, not %s", profile.Repr(id), profile.Repr(model.TaskID(run)))
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("delivery report is empty")
	}
	n := 1
	for _, d := range model.List(run["deliveries"]) {
		if model.Obj(d)["adapter"] == adapter {
			n++
		}
	}
	ref, err := evidence.Write(home, model.TaskID(run), fmt.Sprintf("delivery-%s-%d.json", adapter, n), data)
	if err != nil {
		return err
	}
	entry, err := delivery.Record(run, adapter, report, ref)
	if err != nil {
		return err
	}
	var short any
	if h := model.Str(entry["head"]); h != "" {
		short = h[:12]
	}
	if err := host.Save("delivered", map[string]any{"adapter": adapter, "outcome": entry["outcome"], "head": short,
		"ref": entry["ref"], "resolves": resolves}); err != nil {
		return err
	}
	var suffix strings.Builder
	if r := entry["ref"]; r != nil && r != "" {
		fmt.Fprintf(&suffix, " ref=%v", r)
	}
	fmt.Fprintf(host.stdout, "deliver: %s %v%s\n", adapter, entry["outcome"], suffix.String())
	return nil
}
