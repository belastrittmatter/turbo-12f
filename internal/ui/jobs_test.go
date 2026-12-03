package ui

import (
	"errors"
	"strings"
	"testing"
)

func TestJobFailureMessage(t *testing.T) {
	t.Parallel()
	fallback := errors.New("exit status 2")

	panicTrace := strings.Join([]string{
		"panic: runtime error: invalid memory address or nil pointer dereference",
		"[signal SIGSEGV: segmentation violation code=0x1 addr=0x20 pc=0x88f932]",
		"",
		"goroutine 1 [running]:",
		"github.com/huyle-gradion/turbo-12f/internal/agyrpc.(*agySession).recordToolStep(0x68f96b948, 0x68f9ae120)",
		"\t/src/factory/internal/agyrpc/run.go:167 +0x1f2",
		"github.com/huyle-gradion/turbo-12f/internal/cli.Main({0x68f6de1f0, 0x5, 0x5})",
		"\t/src/factory/internal/cli/cli.go:190 +0x591",
		"main.main()",
		"\t/src/factory/cmd/t12/main.go:16 +0x208",
	}, "\n")

	longStderr := strings.Repeat("info: step output line\n", 20) + "  fatal: final error line  \n"
	shortStderr := "line one\nline two\n"

	cases := []struct {
		name   string
		stderr string
		want   string
	}{
		{
			name:   "panic stack trace surfaces panic line",
			stderr: panicTrace,
			want:   "panic: runtime error: invalid memory address or nil pointer dereference",
		},
		{
			name:   "long panic line is capped at 400 bytes",
			stderr: "panic: " + strings.Repeat("x", 450) + "\nmain.main()\n\t/src/factory/cmd/t12/main.go:16 +0x208\n",
			want:   "panic: " + strings.Repeat("x", 393),
		},
		{
			name:   "long non-panic stderr keeps trimmed last line",
			stderr: longStderr,
			want:   "fatal: final error line",
		},
		{
			name:   "short multi-line stderr keeps full trimmed message",
			stderr: shortStderr,
			want:   "line one\nline two",
		},
		{
			name:   "empty stderr falls back to err.Error",
			stderr: "   \n\t ",
			want:   "exit status 2",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := jobFailureMessage(tc.stderr, fallback); got != tc.want {
				t.Fatalf("jobFailureMessage() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStoppedFailedJobRetainsBoundedFailureLines(t *testing.T) {
	t.Parallel()
	id := "r-fail-logs"

	longLines := make([]string, 0, 60)
	for i := 1; i <= 60; i++ {
		longLines = append(longLines, "line "+strings.Repeat("a", 270)+" #"+string(rune('0'+i%10)))
	}
	s := &Server{Cloud: jobsCloud{jobs: map[string]CloudJobStatus{
		id: {
			Action:    "confirm",
			Running:   false,
			Failed:    "exit status 1",
			StartedAt: 100,
			Lines:     longLines,
		},
	}}}

	if act := s.liveActivityOf(id); act != nil {
		t.Fatalf("liveActivityOf() for stopped job = %+v, want nil", act)
	}
	jv := s.jobViewOf(id)
	if jv.Failed != "exit status 1" {
		t.Fatalf("jobViewOf().Failed = %q, want exit status 1", jv.Failed)
	}
	if len(jv.FailedLines) != maxFailedLines {
		t.Fatalf("len(jobViewOf().FailedLines) = %d, want %d", len(jv.FailedLines), maxFailedLines)
	}
	for _, line := range jv.FailedLines {
		if len(line) > 256 {
			t.Fatalf("failure line exceeded 256 bytes: %d", len(line))
		}
	}

	// Zero captured lines -> nil FailedLines while preserving Failed.
	s.Cloud = jobsCloud{jobs: map[string]CloudJobStatus{
		id: {Action: "ask", Running: false, Failed: "exit status 1", StartedAt: 101},
	}}
	jvEmpty := s.jobViewOf(id)
	if jvEmpty.Failed != "exit status 1" || jvEmpty.FailedLines != nil {
		t.Fatalf("empty failed jobView = %+v, want Failed='exit status 1' and nil FailedLines", jvEmpty)
	}
}

func TestLiveBufferFlushesPartialLineAndExtractsStdoutFailure(t *testing.T) {
	t.Parallel()
	buf := newLiveBuffer(10)
	_, _ = buf.Write([]byte("step 1\nfatal: missing token without newline"))
	lines, _ := buf.snapshot()
	if len(lines) != 2 || lines[1] != "fatal: missing token without newline" {
		t.Fatalf("snapshot() = %+v, want partial line included", lines)
	}
	if got := jobFailureMessageWithLines("", lines, errors.New("exit status 1")); got != "fatal: missing token without newline" {
		t.Fatalf("jobFailureMessageWithLines() = %q, want last meaningful stdout line", got)
	}
}
