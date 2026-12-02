package ui

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type jobsCloud struct {
	stubCloudBackend
	jobs map[string]CloudJobStatus
}

func (c jobsCloud) JobStatus(_ record.Home, key string) (CloudJobStatus, bool) {
	st, ok := c.jobs[key]
	return st, ok
}

func TestOnlyTheLatestJobsErrorIsTheConversationsError(t *testing.T) {
	id := "r-1"
	s := &Server{Cloud: jobsCloud{jobs: map[string]CloudJobStatus{
		id:         {Action: "confirm", Failed: "exit status 2", StartedAt: 100},
		runJob(id): {Action: "run", StartedAt: 200},
	}}}
	if got := s.latestFailure(id); got != "" {
		t.Fatalf("after a newer build the old setup error is still shown: %q", got)
	}
	s.Cloud = jobsCloud{jobs: map[string]CloudJobStatus{
		id:         {Action: "answer", Failed: "agy refused", StartedAt: 300},
		runJob(id): {Action: "run", Failed: "exit status 1", StartedAt: 200},
	}}
	if got := s.latestFailure(id); got != "agy refused" {
		t.Fatalf("a later action's error = %q, want it shown", got)
	}
}
