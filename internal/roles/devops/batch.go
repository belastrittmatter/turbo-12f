package devops

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type Batch struct {
	DryRun func(lane, commit string) (DeployResult, error)

	mu       sync.Mutex
	verdicts map[string]DeployResult
	lastGood string
}

type BatchResult struct {
	Tip     string
	Shared  bool
	Upload  string
	Culprit string
	Probes  []string
}

func (b *Batch) Check(lane, repo, staging, floor, previous, commit string) (record.Verdict, []record.Finding, BatchResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.verdicts == nil {
		b.verdicts = map[string]DeployResult{}
	}
	tip, err := gitio.Exec.RevParse(repo, staging)
	if err != nil {
		return "", nil, BatchResult{}, err
	}
	res := BatchResult{Tip: tip}
	_, res.Shared = b.verdicts[tip]
	tipRun, err := b.run(lane, tip)
	if err != nil {
		return "", nil, res, err
	}
	switch tipRun.Verdict {
	case record.Pass:
		b.lastGood, res.Upload = tip, tipRun.Upload
		return record.Pass, nil, res, nil
	case record.Blocked:
		return record.Blocked, []record.Finding{{ID: "deploy-blocked", Severity: record.Blocking, Rule: "deploy.dry-run",
			Message: "the deploy dry-run of staging could not run; see its report"}}, res, nil
	}
	good := b.lastGood
	if good == "" {
		good = floor
	}
	if res.Culprit, res.Probes, err = b.bisect(lane, repo, good, tip); errors.Is(err, errProbeBlocked) {
		return record.Blocked, []record.Finding{{ID: "deploy-blocked", Severity: record.Blocking, Rule: "deploy.dry-run",
			Message: "a deploy dry-run probe of the bisect could not run; see its report"}}, res, nil
	} else if err != nil {
		return "", nil, res, err
	}
	mine, err := gitio.Run(repo, "rev-list", previous+".."+commit)
	if err != nil {
		return "", nil, res, err
	}
	if !slices.Contains(strings.Fields(mine), res.Culprit) {
		return record.Pass, nil, res, nil
	}
	return record.Fail, []record.Finding{{ID: "deploy-culprit-" + res.Culprit[:12], Severity: record.Blocking, Rule: "deploy.dry-run",
		Message: fmt.Sprintf("the deploy dry-run of staging fails, and the bisect over the merged commits finds the first failing one, %.12s, in this lane's merge; fix the build it breaks", res.Culprit)}}, res, nil
}

var errProbeBlocked = errors.New("deploy dry-run probe blocked")

func (b *Batch) run(lane, commit string) (DeployResult, error) {
	if r, ok := b.verdicts[commit]; ok {
		return r, nil
	}
	r, err := b.DryRun(lane, commit)
	if err != nil {
		return r, err
	}
	if r.Verdict != record.Blocked {
		b.verdicts[commit] = r
	}
	return r, nil
}

func (b *Batch) bisect(lane, repo, good, bad string) (string, []string, error) {
	out, err := gitio.Run(repo, "rev-list", "--first-parent", "--reverse", good+".."+bad)
	if err != nil {
		return "", nil, err
	}
	commits := strings.Fields(out)
	if len(commits) == 0 {
		return bad, nil, nil
	}
	var probes []string
	lo, hi := 0, len(commits)-1
	for lo < hi {
		mid := (lo + hi) / 2
		probes = append(probes, commits[mid])
		r, err := b.run(lane, commits[mid])
		if err != nil {
			return "", probes, err
		}
		if r.Verdict == record.Blocked {
			return "", probes, errProbeBlocked
		}
		if r.Verdict == record.Pass {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return commits[lo], probes, nil
}
