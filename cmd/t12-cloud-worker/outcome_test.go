package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
)

// A run that ends blocked is the factory's answer about the work, so its job exits 0; a crash still fails the job.
func TestOnlyARunThatEndedAsAFactoryOutcomeIsNotAFailedJob(t *testing.T) {
	exit := func(code int) error { return exec.Command("sh", "-c", "exit "+strconv.Itoa(code)).Run() }

	for name, tc := range map[string]struct {
		err     error
		outcome bool
	}{
		"blocked or waiting":       {exit(orchestrator.ExitOutcome), true},
		"blocked, then wrapped":    {fmt.Errorf("run: %w", exit(orchestrator.ExitOutcome)), true},
		"an error of the command":  {exit(1), false},
		"a usage error":            {exit(2), false},
		"killed by a signal":       {exit(137), false},
		"the database is down":     {errors.New("database: connection refused"), false},
		"authentication is absent": {errors.New("GitHub authentication is missing"), false},
		"no error":                 {nil, false},
	} {
		if got := isFactoryOutcome(tc.err); got != tc.outcome {
			t.Errorf("%s: isFactoryOutcome(%v) = %t, want %t", name, tc.err, got, tc.outcome)
		}
	}
}
