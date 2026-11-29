package drive

import (
	"context"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

// FBDrain is the default of Driver.FBDrain: the most the runner waits at its end for events
// still queued for FactoryBench.
const FBDrain = 20 * time.Second

// attempts are the FactoryBench attempts of this invocation, one per run, made when the run first
// needs one. Nothing exists while FACTORYBENCH_URL is unset. The attempt report starts once
// however many lanes ask, so Start runs under the mutex.
type attempts struct {
	mu      sync.Mutex
	version string
	send    *fbreport.Sender
	byTask  map[string]*fbreport.Attempt
	order   []string
}

// open names the factory build for every attempt of this invocation. The git revision is read
// in the folder the programs were installed in.
func (a *attempts) open(d *Driver) {
	if fbreport.Enabled(d.Getenv) {
		if d.Harness == "agy" {
			a.version = fbreport.ConfigVersionWithHarness(d.FB, "agy", d.AgyCmd, d.BinDir, d.Omp.ModelSettings()...)
		} else {
			a.version = fbreport.ConfigVersion(d.FB, d.Omp.Cmd, d.BinDir, d.Omp.Settings()...)
		}
	}
}

// begin starts the run's attempt and returns it; nil when not reporting.
func (a *attempts) begin(d *Driver, taskID string) *fbreport.Attempt {
	if !fbreport.Enabled(d.Getenv) {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	attempt := a.byTask[taskID]
	if attempt == nil {
		run, err := d.record(taskID)
		if err != nil {
			return nil
		}
		if a.send == nil {
			a.send = fbreport.NewSender(d.FB, d.Home.DB)
			a.send.Resume()
		}
		attempt = fbreport.NewAttempt(run, withEngineer(a.version, run), d.eventLog(taskID), a.send)
		if a.byTask == nil {
			a.byTask = map[string]*fbreport.Attempt{}
		}
		a.byTask[taskID], a.order = attempt, append(a.order, taskID)
	}
	attempt.Start()
	return attempt
}

// withEngineer is the factory config version of a run: a deep run names its Engineer mode, so
// FactoryBench tells the arms apart. A tdd run keeps the version as it is.
func withEngineer(version string, run model.Run) string {
	if version == "" || !model.IsDeep(run) {
		return version
	}
	return version + "+engineer:" + model.EngineerDeep
}

// started is the run's attempt if it has begun one.
func (a *attempts) started(taskID string) *fbreport.Attempt {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.byTask[taskID]
}

// checks reports the check results a step left in the run's event log.
func (a *attempts) checks(taskID string) {
	if attempt := a.started(taskID); attempt != nil {
		attempt.ReportChecks()
	}
}

// waits reports, for each run on the board that has an attempt, whether it waits for a person.
func (a *attempts) waits(rows []Row) {
	for _, row := range rows {
		if attempt := a.started(row.TaskID); attempt != nil && row.Unit == "" {
			attempt.Human(row.Next)
		}
	}
}

// reportUsage reports what a worker session billed; attempt is nil when not reporting.
func reportUsage(attempt *fbreport.Attempt, session, kind string, took time.Duration, billed []omprpc.ModelUsage) {
	if attempt == nil || len(billed) == 0 {
		return
	}
	usage := make([]fbreport.Usage, len(billed))
	for i, m := range billed {
		usage[i] = fbreport.Usage(m)
	}
	attempt.Usage(session, kind, took, usage)
}

// finish ends every attempt: failed, with the reason the run was given up on, or completed. It
// then gives the queued events limit to go out.
func (a *attempts) finish(limit time.Duration, stuckReason func(taskID string) string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, taskID := range a.order {
		reason := stuckReason(taskID)
		status := "completed"
		if reason != "" {
			status = "failed"
		}
		a.byTask[taskID].Finish(status, truncate(reason, 200))
	}
	if a.send != nil {
		a.send.Wait(limit)
	}
}

// eventLog reads the run's hash-chained event log from the database, line by line, for the FactoryBench attempt.
func (d *Driver) eventLog(taskID string) fbreport.EventLog {
	return func() [][]byte {
		rows, err := d.Home.DB.ReadEvents(context.Background(), model.RunStream(taskID), 0, 0)
		if err != nil {
			return nil
		}
		lines := make([][]byte, len(rows))
		for i, r := range rows {
			lines[i] = r.Line
		}
		return lines
	}
}
