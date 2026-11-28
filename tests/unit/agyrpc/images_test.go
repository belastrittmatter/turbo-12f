package agyrpc_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/agyrpc"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/fakeomp"
)

type panicStarter struct{ t *testing.T }

func (s panicStarter) Start([]string, string, []string) (omprpc.Proc, error) {
	s.t.Fatal("agy process must not be spawned when images are attached")
	return nil, nil
}

func TestRunWorkerRejectsImageInputExplicitly(t *testing.T) {
	t.Parallel()
	out := agyrpc.RunWorker(omprpc.Spec{
		Argv:       []string{"agy"},
		Dir:        t.TempDir(),
		Prompt:     "Inspect screenshot",
		Images:     []omprpc.Image{{Name: "shot.png", MIMEType: "image/png", Data: []byte("pngdata")}},
		Timeout:    10 * time.Second,
		Transcript: filepath.Join(t.TempDir(), "transcript.jsonl"),
		Starter:    panicStarter{t},
		Clock:      fakeomp.NewClock(),
	})
	if out.Status != omprpc.StatusError {
		t.Fatalf("status = %s, want error", out.Status)
	}
	if !strings.Contains(strings.ToLower(out.Detail), "image") {
		t.Fatalf("detail %q should explain image incompatibility", out.Detail)
	}
}
