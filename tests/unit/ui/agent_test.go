package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

func TestAnOperatorChoosesTheAgentNewWorkRunsOn(t *testing.T) {
	t.Setenv("T12_HARNESS", "omp")
	t.Setenv("T12_MODEL", "anthropic/claude-sonnet-5-5")
	t.Setenv("T12_THINKING", "high")
	t.Setenv("SSH_CONNECTION", "10.0.0.1 22 10.0.0.2 22")
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "editor@example.com", "bakery-blog", "editor")
	for name, c := range map[string]struct {
		session string
		form    url.Values
		want    int
	}{
		"a Member":           {editor, url.Values{"harness": {"agy"}, "model": {"gemini-4-neon"}}, http.StatusForbidden},
		"unknown harness":    {op, url.Values{"harness": {"spaceship"}, "model": {"x"}}, http.StatusBadRequest},
		"no model":           {op, url.Values{"harness": {"omp"}, "model": {" "}}, http.StatusBadRequest},
		"bad thinking":       {op, url.Values{"harness": {"agy"}, "model": {"gemini-4-neon"}, "thinking": {"turbo"}}, http.StatusBadRequest},
		"agy max disallowed": {op, url.Values{"harness": {"agy"}, "model": {"gemini-4-neon"}, "thinking": {"max"}}, http.StatusBadRequest},
		"agy off disallowed": {op, url.Values{"harness": {"agy"}, "model": {"gemini-4-neon"}, "thinking": {"off"}}, http.StatusBadRequest},
		"claude minimal":     {op, url.Values{"harness": {"claude"}, "model": {"claude-sonnet-5-5"}, "thinking": {"minimal"}}, http.StatusBadRequest},
		"omp off allowed":    {op, url.Values{"harness": {"omp"}, "model": {"anthropic/claude-sonnet-5-5"}, "thinking": {"off"}}, http.StatusOK},
	} {
		if rec := a.post("/api/agent", c.form, c.session); rec.Code != c.want {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if err := os.Remove(filepath.Join(a.home.Dir, "access", "agent.json")); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	agentPage := decode[struct {
		Harness        string
		Model          string
		Thinking       string
		ThinkingLevels map[string][]string
	}](t, a.get("/api/agent", editor))
	if agentPage.Harness != "omp" || agentPage.Model != "anthropic/claude-sonnet-5-5" || agentPage.Thinking != "high" {
		t.Fatalf("before a choice the app shows the host's agent: %+v", agentPage)
	}
	if !slices.Equal(agentPage.ThinkingLevels["agy"], []string{"low", "medium", "high", "xhigh"}) ||
		!slices.Equal(agentPage.ThinkingLevels["omp"], []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}) ||
		!slices.Equal(agentPage.ThinkingLevels["claude"], []string{"low", "medium", "high", "xhigh", "max"}) {
		t.Fatalf("unexpected thinkingLevels: %+v", agentPage.ThinkingLevels)
	}
	if rec := a.post("/api/agent", url.Values{"harness": {"agy"}, "model": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("choose agy: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/requests", url.Values{"text": {"A to-do app"}, "product": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	a.callsAfter(1, op, "/api/home")
	env, err := os.ReadFile(a.calls + ".env")
	if err != nil || strings.TrimSpace(string(env)) != "agy gemini-4-neon medium no-ssh" {
		t.Fatalf("the request ran with %q (%v), want agy, gemini-4-neon, medium and no SSH markers", env, err)
	}
	if rec := a.post("/api/agent", url.Values{"harness": {"agy"}, "model": {"gemini-4-neon-xhigh"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("choose legacy agy slug: %d %s", rec.Code, rec.Body.String())
	}
	if got := decode[struct{ Harness, Model, Thinking string }](t, a.get("/api/agent", editor)); got.Model != "gemini-4-neon" || got.Thinking != "xhigh" {
		t.Fatalf("legacy slug normalized to %+v, want gemini-4-neon + xhigh", got)
	}
	if rec := a.post("/api/agent", url.Values{"harness": {"agy"}, "model": {"gemini-4-hydrogen"}, "thinking": {"high"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("choose agy with explicit thinking: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/requests", url.Values{"text": {"Another app"}, "product": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("start second: %d %s", rec.Code, rec.Body.String())
	}
	a.callsAfter(2, op, "/api/home")
	env2, err := os.ReadFile(a.calls + ".env")
	if err != nil || !strings.Contains(string(env2), "agy gemini-4-hydrogen high no-ssh") {
		t.Fatalf("second request env = %q (%v), want agy gemini-4-hydrogen high no-ssh", env2, err)
	}
}

func TestClearingThinkingToHarnessDefaultExportsEmptyT12Thinking(t *testing.T) {
	t.Setenv("T12_THINKING", "high")
	dir := t.TempDir()
	h, err := record.Open(filepath.Join(dir, "home"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devops.InitLocalProduct(h, devops.InitOptions{Slug: "bakery-blog"}); err != nil {
		t.Fatal(err)
	}
	acc := access.Store{Dir: filepath.Join(h.Dir, "access"), Now: func() time.Time { return time.Date(2026, 11, 22, 20, 0, 0, 0, time.UTC) }}
	seenEnv := filepath.Join(dir, "env")
	fake := filepath.Join(dir, "t12")
	if err := exefile.Write(fake, []byte("#!/bin/sh\nprintf '%s:%s\\n' \"${T12_THINKING+SET}\" \"$T12_THINKING\" > '"+seenEnv+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := (&ui.Server{Home: h, Access: acc, BaseURL: base, Log: &syncLog{}, T12: fake}).Handler()
	a := &app{t: t, srv: srv, acc: acc, home: h, log: &syncLog{}, origin: base, calls: seenEnv}
	op := a.operator()
	if rec := a.post("/api/agent", url.Values{"harness": {"omp"}, "model": {"anthropic/claude-sonnet-5-5"}, "thinking": {""}}, op); rec.Code != http.StatusOK {
		t.Fatalf("set omp default thinking: %d %s", rec.Code, rec.Body.String())
	}
	if rec := a.post("/api/requests", url.Values{"text": {"A to-do app"}, "product": {"bakery-blog"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("start: %d %s", rec.Code, rec.Body.String())
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if raw, err := os.ReadFile(seenEnv); err == nil && len(raw) > 0 {
			if strings.TrimSpace(string(raw)) != "SET:" {
				t.Fatalf("child T12_THINKING state = %q, want SET: so envfile cannot re-inject host default", raw)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("fake t12 never ran")
}

func TestABrokenAgentSettingIsShownAndChosenAgain(t *testing.T) {
	t.Parallel()
	a := newApp(t)
	op := a.operator()
	for name, raw := range map[string]string{
		"bad harness":  `{"harness":"retired"}`,
		"bad thinking": `{"harness":"agy","model":"gemini-4-neon","thinking":"max"}`,
	} {
		if err := os.WriteFile(filepath.Join(a.home.Dir, "access", "agent.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := decode[struct {
			Set   bool
			Error string
		}](t, a.get("/api/agent", op)); got.Set || !strings.Contains(got.Error, "choose the agent again") {
			t.Fatalf("%s: broken setting must be reported: %+v", name, got)
		}
		if rec := a.post("/api/requests", url.Values{"text": {"A to-do app"}, "product": {"bakery-blog"}}, op); rec.Code == http.StatusOK {
			t.Fatalf("%s: work started on a broken agent setting", name)
		}
	}
	if rec := a.post("/api/agent", url.Values{"harness": {"omp"}, "model": {"anthropic/claude-sonnet-5-5"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("choosing again: %d %s", rec.Code, rec.Body.String())
	}
	if got := decode[struct {
		Set   bool
		Error string
	}](t, a.get("/api/agent", op)); !got.Set || got.Error != "" {
		t.Fatalf("after choosing again: %+v", got)
	}
}
