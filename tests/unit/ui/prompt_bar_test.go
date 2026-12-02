package ui_test

import (
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
)

func TestConversationStartAcceptsAgentOverrideWithValidation(t *testing.T) {
	a := newApp(t)
	op := a.operator()
	editor := a.member(op, "editor@example.com", "bakery-blog", "developer")

	if rec := a.post("/api/agent", url.Values{"harness": {"agy"}, "model": {"gemini-4-neon"}, "thinking": {"medium"}}, op); rec.Code != http.StatusOK {
		t.Fatalf("set agent: %d %s", rec.Code, rec.Body.String())
	}

	badCases := []struct {
		name    string
		session string
		form    url.Values
		want    int
	}{
		{"bad thinking", op, url.Values{"text": {"x"}, "project": {"bakery-blog"}, "harness": {"agy"}, "model": {"gemini-4-neon"}, "thinking": {"max"}}, http.StatusBadRequest},
		{"member agent override", editor, url.Values{"text": {"x"}, "project": {"bakery-blog"}, "harness": {"claude"}, "model": {"claude-opus-5-5"}}, http.StatusForbidden},
	}
	for _, tc := range badCases {
		if rec := a.post("/api/conversations", tc.form, tc.session); rec.Code != tc.want {
			t.Fatalf("%s = %d %s, want %d", tc.name, rec.Code, rec.Body.String(), tc.want)
		}
	}
	if _, err := os.Stat(a.calls); !os.IsNotExist(err) {
		t.Fatalf("invalid requests should not spawn t12, calls file exists")
	}

	rec := a.post("/api/conversations", url.Values{
		"text":     {"Build recipe search"},
		"project":  {"bakery-blog"},
		"harness":  {"omp"},
		"model":    {"anthropic/claude-opus-5-5"},
		"thinking": {"high"},
	}, op)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid POST /api/conversations = %d %s", rec.Code, rec.Body.String())
	}
	_ = a.callsAfter(1, op, "/api/home")
	envBytes, err := os.ReadFile(a.calls + ".env")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(envBytes), "omp anthropic/claude-opus-5-5 high") {
		t.Fatalf("calls.env = %q, want overridden omp anthropic/claude-opus-5-5 high", string(envBytes))
	}
	agentAfter := decode[struct {
		Harness  string `json:"harness"`
		Model    string `json:"model"`
		Thinking string `json:"thinking"`
	}](t, a.get("/api/agent", op))
	if agentAfter.Harness != "agy" || agentAfter.Model != "gemini-4-neon" || agentAfter.Thinking != "medium" {
		t.Fatalf("default agent was mutated on conversation start: %+v", agentAfter)
	}
}
