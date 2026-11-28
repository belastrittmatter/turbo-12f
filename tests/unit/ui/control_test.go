package ui_test

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

type halted struct{ Job, By string }

type controlPayload struct {
	Busy    bool
	Failed  string
	Job     string
	Working bool
	Paused  *halted
	Stopped *halted
}

// workingT12 swaps the app's t12 for one that writes its call and then works until a signal ends it.
func (a *app) workingT12(t *testing.T) {
	t.Helper()
	a.scriptedT12(t, "")
}

// scriptedT12 is workingT12 with shell lines run before the work starts (a trap, say). The fake writes its
// pid to the file pid next to calls.
func (a *app) scriptedT12(t *testing.T, before string) *ui.Server {
	t.Helper()
	dir := t.TempDir()
	a.calls = filepath.Join(dir, "calls")
	fake := filepath.Join(dir, "t12")
	script := "#!/bin/sh\n" + before + "\necho $$ > '" + filepath.Join(dir, "pid") + "'\nfor a in \"$@\"; do printf '%s|' \"$a\"; done >> '" + a.calls + "'\necho >> '" + a.calls + "'\nwhile [ -d '" + dir + "' ]; do sleep 0.05; done\n"
	if err := exefile.Write(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := &ui.Server{Home: a.home, Access: a.acc, BaseURL: base, Log: a.log, T12: fake}
	a.srv = srv.Handler()
	return srv
}

func (a *app) control(t *testing.T, req, session string, until func(controlPayload, requestPayload) bool) controlPayload {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		c := decode[controlPayload](t, a.get("/api/r/"+req+"/conversation", session))
		if until(c, decode[requestPayload](t, a.get("/api/r/"+req, session))) {
			return c
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversation page did not get there: %+v", c)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (a *app) lastCall(t *testing.T, want int) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		raw, _ := os.ReadFile(a.calls)
		if done := string(raw[:max(0, strings.LastIndexByte(string(raw), '\n'))]); done != "" {
			if lines := strings.Split(done, "\n"); len(lines) >= want {
				return lines[len(lines)-1]
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("t12 was not called %d times:\n%s", want, raw)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Pause ends the work without calling it a failure and Resume starts it again; Stop ends it for good. The build
// answers to the person who runs it, the conversation to its Editors.
func TestPauseResumeAndStopTheFactorysWork(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.workingT12(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")
	at := "|--home|" + a.home.Dir + "|--request|" + req + "|"

	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("pause with nothing running: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}
	if call := a.lastCall(t, 1); call != "run"+at {
		t.Fatalf("build handed to t12: %s", call)
	}
	a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "run" })
	if rec := a.post("/api/r/"+req+"/pause", nil, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer paused the build: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body.String())
	}
	c := a.control(t, req, op, func(_ controlPayload, p requestPayload) bool { return !p.Busy })
	if c.Job != "" || c.Paused == nil || c.Paused.Job != "run" || c.Paused.By != "lan@example.com" || c.Stopped != nil || c.Failed != "" {
		t.Fatalf("a paused build: %+v", c)
	}
	if p := decode[requestPayload](t, a.get("/api/r/"+req, op)); p.Failed != "" {
		t.Errorf("the pause shows as a failure: %q", p.Failed)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body.String())
	}
	if call := a.lastCall(t, 2); call != "run"+at {
		t.Fatalf("resume handed to t12: %s", call)
	}
	c = a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "run" })
	if c.Paused != nil {
		t.Errorf("the resumed build still shows paused: %+v", c)
	}
	if rec := a.post("/api/r/"+req+"/stop", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", rec.Code, rec.Body.String())
	}
	c = a.control(t, req, op, func(_ controlPayload, p requestPayload) bool { return !p.Busy })
	if c.Stopped == nil || c.Stopped.Job != "run" || c.Paused != nil || c.Failed != "" {
		t.Fatalf("a stopped build: %+v", c)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("resume after a stop: %d", rec.Code)
	}

	if rec := a.post("/api/r/"+req+"/answer", url.Values{"text": {"Moderate every comment"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("answer: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 3)
	a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "ask" && c.Busy })
	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("pause the answer: %d %s", rec.Code, rec.Body.String())
	}
	c = a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return !c.Busy })
	if c.Paused == nil || c.Paused.Job != "ask" || c.Failed != "" {
		t.Fatalf("a paused answer: %+v", c)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("resume the answer: %d %s", rec.Code, rec.Body.String())
	}
	if call := a.lastCall(t, 4); call != "ask"+at+"--resume|" {
		t.Fatalf("the resumed answer handed to t12: %s", call)
	}
}

// A pause that lands as the job ends on its own leaves nothing paused: the work finished.
func TestAPauseAsTheJobEndsOnItsOwnLeavesNothingPaused(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.scriptedT12(t, "trap 'exit 0' TERM")
	op := a.operator()
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")
	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)
	a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == "run" && c.Working })
	if rec := a.post("/api/r/"+req+"/pause", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("pause: %d %s", rec.Code, rec.Body.String())
	}
	c := a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return !c.Working })
	if c.Paused != nil || c.Stopped != nil || c.Job != "" || c.Failed != "" {
		t.Fatalf("a build that finished as it was paused: %+v", c)
	}
}

// After a restart the server remembers no job, but the turn is still unanswered: Resume starts the answer again.
func TestResumeRestartsAnAnswerTheFactoryNeverFinished(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	a.workingT12(t)
	op := a.operator()
	viewer := a.member(op, "viewer@example.com", "bakery-blog", "viewer")
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusConflict {
		t.Errorf("resume with nothing pending: %d", rec.Code)
	}
	state := `{"version":1,"turns":1,"pending":true,"messages":[{"from":"person","text":"Add comments","turn":1}]}`
	if _, err := a.home.Blob(req, "context/state.json", []byte(state)); err != nil {
		t.Fatal(err)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, viewer); rec.Code != http.StatusForbidden {
		t.Errorf("a Viewer resumed the answer: %d", rec.Code)
	}
	if rec := a.post("/api/r/"+req+"/resume", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("resume: %d %s", rec.Code, rec.Body.String())
	}
	if call, want := a.lastCall(t, 1), "ask|--home|"+a.home.Dir+"|--request|"+req+"|--resume|"; call != want {
		t.Fatalf("the resumed answer handed to t12: %s, want %s", call, want)
	}
}

// Close returns only once every job has ended, and a job that ignores SIGTERM gets SIGKILL.
func TestCloseEndsAJobThatIgnoresSIGTERM(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	srv := a.scriptedT12(t, "trap '' TERM")
	op := a.operator()
	const req = "r-20261122-100000-abab"
	a.openedOnBakery(t, req, "lan@example.com")
	if rec := a.post("/api/r/"+req+"/build", nil, op); rec.Code != http.StatusOK {
		t.Fatalf("build: %d %s", rec.Code, rec.Body.String())
	}
	a.lastCall(t, 1)
	raw, _ := os.ReadFile(filepath.Join(filepath.Dir(a.calls), "pid"))
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		t.Fatalf("the fake t12 pid: %q", raw)
	}
	srv.Close()
	deadline := time.Now().Add(2 * time.Second)
	for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
		if time.Now().After(deadline) {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
			t.Fatal("the job outlived Close")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestSlowExitPauseAndStopPreserveControlState(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		startPath string
		startForm url.Values
		haltPath  string
		wantJob   string
		wantPause bool
	}{
		{name: "pause-build", startPath: "/build", haltPath: "/pause", wantJob: "run", wantPause: true},
		{name: "stop-build", startPath: "/build", haltPath: "/stop", wantJob: "run", wantPause: false},
		{name: "pause-ask", startPath: "/answer", startForm: url.Values{"text": {"Moderate every comment"}}, haltPath: "/pause", wantJob: "ask", wantPause: true},
		{name: "stop-ask", startPath: "/answer", startForm: url.Values{"text": {"Moderate every comment"}}, haltPath: "/stop", wantJob: "ask", wantPause: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := newApp(t)
			gate := t.TempDir()
			termed := filepath.Join(gate, "termed")
			release := filepath.Join(gate, "release")
			t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o600) })
			trap := "trap 'touch \"" + termed + "\"; while [ ! -e \"" + release + "\" ] && [ -d \"" + gate + "\" ]; do sleep 0.02; done; exit 1' TERM"
			a.scriptedT12(t, trap)
			op := a.operator()
			const req = "r-20261122-100000-abab"
			a.openedOnBakery(t, req, "lan@example.com")

			if rec := a.post("/api/r/"+req+tc.startPath, tc.startForm, op); rec.Code != http.StatusOK {
				t.Fatalf("start %s: %d %s", tc.startPath, rec.Code, rec.Body.String())
			}
			a.lastCall(t, 1)
			a.control(t, req, op, func(c controlPayload, _ requestPayload) bool { return c.Job == tc.wantJob && c.Working })

			if rec := a.post("/api/r/"+req+tc.haltPath, nil, op); rec.Code != http.StatusOK {
				t.Fatalf("halt %s: %d %s", tc.haltPath, rec.Code, rec.Body.String())
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				if _, err := os.Stat(termed); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("fake t12 did not enter SIGTERM handler")
				}
				time.Sleep(10 * time.Millisecond)
			}

			mid := decode[controlPayload](t, a.get("/api/r/"+req+"/conversation", op))
			midReq := decode[requestPayload](t, a.get("/api/r/"+req, op))
			if !mid.Working || mid.Busy != (tc.wantJob == "ask") || mid.Job != "" || mid.Failed != "" {
				t.Fatalf("while exiting after %s: %+v", tc.haltPath, mid)
			}
			if !midReq.Busy || midReq.Building != (tc.wantJob == "run") {
				t.Fatalf("request status while exiting after %s: %+v", tc.haltPath, midReq)
			}
			if tc.wantPause {
				if mid.Paused == nil || mid.Paused.Job != tc.wantJob || mid.Stopped != nil {
					t.Fatalf("while exiting after pause: %+v", mid)
				}
			} else if mid.Stopped == nil || mid.Stopped.Job != tc.wantJob || mid.Paused != nil {
				t.Fatalf("while exiting after stop: %+v", mid)
			}

			if err := os.WriteFile(release, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			after := a.control(t, req, op, func(c controlPayload, p requestPayload) bool { return !c.Working && !p.Busy })
			if after.Job != "" || after.Failed != "" {
				t.Fatalf("after exit after %s: %+v", tc.haltPath, after)
			}
			if tc.wantPause {
				if after.Paused == nil || after.Paused.Job != tc.wantJob || after.Stopped != nil {
					t.Fatalf("after exit after pause: %+v", after)
				}
			} else if after.Stopped == nil || after.Stopped.Job != tc.wantJob || after.Paused != nil {
				t.Fatalf("after exit after stop: %+v", after)
			}
		})
	}
}
