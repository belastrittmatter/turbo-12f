package cli_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
)

func runCLI(deps cli.Deps, args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := cli.Main(args, &out, &errOut, deps)
	return code, out.String(), errOut.String()
}

func TestConsolidatedStatusDecisionsAndUnescapedJSON(t *testing.T) {
	t.Parallel()
	home := recordtest.New(t)
	const req = "r-20261126-130000-verbs"
	if _, err := home.Create(req, map[string]any{"title": "A < B & C > D"}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.WriteDecision(record.Decision{
		ID:            "dec-auto-1",
		Request:       req,
		Kind:          "decided-for-you",
		Question:      "Feed format <xml> & json?",
		Options:       []string{"rss", "atom"},
		Choice:        "rss",
		Reason:        "Standard <default> & safe",
		By:            "factory:context-creator",
		DecidedForYou: true,
		Changeable:    true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := home.WriteDecision(record.Decision{
		ID:       "dec-human-1",
		Request:  req,
		Kind:     "confirm",
		Question: "Confirm build?",
		Options:  []string{"confirm", "not yet"},
		Choice:   "confirm",
		Reason:   "Reviewed",
		By:       "person:alice",
	}); err != nil {
		t.Fatal(err)
	}

	code, bareOut, errOut := runCLI(cli.Deps{DB: home.DB}, "status", "--home", home.Dir)
	if code != 0 || !strings.Contains(bareOut, req+"\tA < B & C > D\n  ") {
		t.Fatalf("bare status: code=%d out=%q err=%q", code, bareOut, errOut)
	}

	code, listOut, errOut := runCLI(cli.Deps{DB: home.DB}, "request", "list", "--home", home.Dir)
	if code != 0 || !strings.Contains(listOut, req+"\tasking\tA < B & C > D\n") {
		t.Fatalf("request list: code=%d out=%q err=%q", code, listOut, errOut)
	}

	for _, extra := range [][]string{{}, {"--detailed"}, {"--json"}} {
		topArgs := append([]string{"status", "--home", home.Dir, "--request", req}, extra...)
		reqArgs := append([]string{"request", "status", "--home", home.Dir, "--request", req}, extra...)
		c1, o1, e1 := runCLI(cli.Deps{DB: home.DB}, topArgs...)
		c2, o2, e2 := runCLI(cli.Deps{DB: home.DB}, reqArgs...)
		if c1 != 0 || c2 != 0 || o1 != o2 {
			t.Fatalf("status %v mismatch: (%d, %q, %q) vs (%d, %q, %q)", extra, c1, o1, e1, c2, o2, e2)
		}
		if len(extra) == 1 && extra[0] == "--json" {
			if strings.Contains(o1, `\u003c`) || strings.Contains(o1, `\u0026`) || !strings.Contains(o1, "A < B & C > D") {
				t.Fatalf("status --json escaped HTML: %q", o1)
			}
			var st record.Status
			if err := json.Unmarshal([]byte(o1), &st); err != nil || st.Request != req {
				t.Fatalf("invalid status json: %v (%q)", err, o1)
			}
		}
	}

	for _, extra := range [][]string{{}, {"--detailed"}, {"--json"}} {
		topArgs := append([]string{"decisions", "--home", home.Dir, "--request", req}, extra...)
		reqArgs := append([]string{"request", "decisions", "--home", home.Dir, "--request", req}, extra...)
		c1, o1, e1 := runCLI(cli.Deps{DB: home.DB}, topArgs...)
		c2, o2, e2 := runCLI(cli.Deps{DB: home.DB}, reqArgs...)
		if c1 != 0 || c2 != 0 || o1 != o2 {
			t.Fatalf("decisions %v mismatch: (%d, %q, %q) vs (%d, %q, %q)", extra, c1, o1, e1, c2, o2, e2)
		}
		switch {
		case len(extra) == 0:
			if !strings.Contains(o1, "dec-auto-1") || strings.Contains(o1, "dec-human-1") {
				t.Fatalf("plain decisions should show only decided-for-you: %q", o1)
			}
		case extra[0] == "--detailed":
			if !strings.Contains(o1, "dec-auto-1") || !strings.Contains(o1, "dec-human-1") {
				t.Fatalf("detailed decisions should show all: %q", o1)
			}
		case extra[0] == "--json":
			if strings.Contains(o1, `\u003c`) || strings.Contains(o1, `\u0026`) {
				t.Fatalf("decisions --json escaped HTML: %q", o1)
			}
			var ds []record.Decision
			if err := json.Unmarshal([]byte(o1), &ds); err != nil || len(ds) != 2 {
				t.Fatalf("invalid decisions json: %v (%q)", err, o1)
			}
		}
	}

	deps := cli.Deps{
		DB: home.DB,
		CheckGitHubAuth: func() (ghrepo.AuthStatus, error) {
			return ghrepo.AuthStatus{Authenticated: true, Login: "alice", Name: "A < B & C", Host: "github.com"}, nil
		},
	}
	code, repoOut, errOut := runCLI(deps, "repo", "auth", "--json")
	if code != 0 || strings.Contains(repoOut, `\u003c`) || !strings.Contains(repoOut, "A < B & C") {
		t.Fatalf("repo auth --json escaped HTML or failed: code=%d out=%q err=%q", code, repoOut, errOut)
	}
}
