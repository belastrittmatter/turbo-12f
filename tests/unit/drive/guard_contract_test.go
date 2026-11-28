package drive_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/approvals"
	"github.com/huyle-gradion/turbo-12f/internal/ccrpc"
	"github.com/huyle-gradion/turbo-12f/internal/docs"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/tests/support/cagehost"
)

func TestGuardTSContractsAndGlobMatchMatchGo(t *testing.T) {
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun is not on PATH")
	}
	if cagehost.Inside() {
		if err := exec.Command("bun", "--version").Run(); err != nil {
			t.Skip("inside a Landlock cage that cannot run bun: " + err.Error())
		}
	}

	guardTS, err := filepath.Abs(filepath.Join("..", "..", "..", "assets", "adapters", "omp", "guard.ts"))
	if err != nil {
		t.Fatal(err)
	}
	type globCase struct {
		Glob string `json:"glob"`
		Path string `json:"path"`
	}
	cases := []globCase{
		{"**/*.test.ts", "a.test.ts"},
		{"**/*.test.ts", "nested/dir/a.test.ts"},
		{"src/**", "src/a/b.ts"},
		{"src/**", "other/src/a.ts"},
		{"file?.go", "file1.go"},
		{"file?.go", "file12.go"},
		{"[a-c].go", "b.go"},
		{"[!a-c].go", "d.go"},
		{"[!a-c].go", "b.go"},
		{"[a[b].go", "[.go"},
		{"[a[b].go", "x.go"},
	}
	casesJSON, _ := json.Marshal(cases)
	script := `
import { APPROVAL_CONTRACT, DOCS_CONTRACT, CLAUDE_SERVER, globMatch } from ` + "`" + guardTS + "`" + `;
const cases = ` + string(casesJSON) + `;
console.log(JSON.stringify({
	modes: [...APPROVAL_CONTRACT.modes],
	timedOut: APPROVAL_CONTRACT.timedOut,
	waitTimeoutMs: APPROVAL_CONTRACT.waitTimeoutMs,
	hookTimeoutMs: APPROVAL_CONTRACT.hookTimeoutMs,
	docsServer: DOCS_CONTRACT.server,
	docsTools: [...DOCS_CONTRACT.tools],
	claudeServer: CLAUDE_SERVER,
	matches: cases.map(c => globMatch(c.glob, c.path)),
}));
`
	out, err := exec.Command("bun", "-e", script).Output()
	if err != nil {
		t.Fatalf("bun guard contract check failed: %v", err)
	}
	var got struct {
		Modes         []string `json:"modes"`
		TimedOut      string   `json:"timedOut"`
		WaitTimeoutMs int64    `json:"waitTimeoutMs"`
		HookTimeoutMs int64    `json:"hookTimeoutMs"`
		DocsServer    string   `json:"docsServer"`
		DocsTools     []string `json:"docsTools"`
		ClaudeServer  string   `json:"claudeServer"`
		Matches       []bool   `json:"matches"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode bun output %q: %v", out, err)
	}

	wantModes := []string{string(approvals.Review), string(approvals.Default), string(approvals.Auto), string(approvals.Turbo)}
	if !reflect.DeepEqual(got.Modes, wantModes) {
		t.Errorf("APPROVAL_CONTRACT.modes = %v, want %v", got.Modes, wantModes)
	}
	if got.TimedOut != approvals.TimedOut {
		t.Errorf("APPROVAL_CONTRACT.timedOut = %q, want %q", got.TimedOut, approvals.TimedOut)
	}
	if got.WaitTimeoutMs != approvals.WaitTimeout.Milliseconds() {
		t.Errorf("APPROVAL_CONTRACT.waitTimeoutMs = %d, want %d", got.WaitTimeoutMs, approvals.WaitTimeout.Milliseconds())
	}
	if got.HookTimeoutMs != approvals.HookTimeout.Milliseconds() {
		t.Errorf("APPROVAL_CONTRACT.hookTimeoutMs = %d, want %d", got.HookTimeoutMs, approvals.HookTimeout.Milliseconds())
	}
	if got.DocsServer != docs.Server || !reflect.DeepEqual(got.DocsTools, docs.Tools) {
		t.Errorf("DOCS_CONTRACT = (%q, %v), want (%q, %v)", got.DocsServer, got.DocsTools, docs.Server, docs.Tools)
	}
	if got.ClaudeServer != ccrpc.Server {
		t.Errorf("CLAUDE_SERVER = %q, want %q", got.ClaudeServer, ccrpc.Server)
	}
	for i, c := range cases {
		want := globs.Match(c.Path, []string{c.Glob})
		if got.Matches[i] != want {
			t.Errorf("glob parity mismatch for glob=%q path=%q: ts=%v go=%v", c.Glob, c.Path, got.Matches[i], want)
		}
	}
}
