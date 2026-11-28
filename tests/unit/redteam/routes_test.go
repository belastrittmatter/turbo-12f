package redteam_test

import (
	"encoding/json"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/redteam"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

func TestRoutesDiscoveryAndOriginProbesOffline(t *testing.T) {
	_, wt, base, home := laneRepo(t)
	src := strings.Join([]string{
		`app.get('/posts', listPosts)`,
		`app.post('/admin/posts', createPost)`,
		`app.post('/admin/posts', duplicateHandler)`,
		`app.patch("/posts/:slug", patchPost)`,
		`app.delete('/posts/:id', deletePost)`,
		"const router = HttpRouter.empty.pipe(",
		"  HttpRouter.get('/healthz', ok),",
		"  HttpRouter.del(`/sessions/${req.id}`, logout),",
		")",
		`const api = HttpApiGroup.make("todos")`,
		`  .add(HttpApiEndpoint.get("list", "/todos"))`,
		`  .add(HttpApiEndpoint.post("create", "/todos"))`,
		"  .add(HttpApiEndpoint.put(\"updateTodo\")`/api/todos/${idParam}`)",
		"  .add(HttpApiEndpoint.del(\"remove\", `/todos/${HttpApiSchema.param(\"id\", Schema.NumberFromString)}`))",
		`await env.KV.put("redirect", "/dashboard")`,
		`cookies.delete("session", "/admin")`,
		`const next = searchParams.get("next", "/home")`,
		"",
	}, "\n")
	commitFiles(t, wt, map[string]string{"src/routes.ts": src})

	var originScript string
	fakeCage := func(s runner.Spec) (runner.Observation, error) {
		originScript = s.Argv[2]
		return runner.Observation{Stdout: ""}, nil
	}

	var attackRoutes []string
	session := func(s omprpc.Spec) omprpc.Outcome {
		_, body, ok := strings.Cut(s.Prompt, "\n--- context (JSON) ---\n")
		if !ok {
			t.Fatalf("attacker prompt lacks JSON context")
		}
		rawJSON, _, ok := strings.Cut(body, "\n\nIn your shell:")
		if !ok {
			t.Fatalf("attacker prompt lacks shell footer")
		}
		var ctx struct {
			Routes []string `json:"routes"`
		}
		if err := json.Unmarshal([]byte(rawJSON), &ctx); err != nil {
			t.Fatalf("decode attacker prompt JSON: %v", err)
		}
		attackRoutes = ctx.Routes
		s.OnCall(redteam.AttackerTool, map[string]any{"findings": []any{}, "checked": []any{}})
		return omprpc.Outcome{Status: omprpc.StatusAccepted, Turns: 1}
	}

	res, err := redteam.Run(redteam.Input{
		Home: home, Request: req, Lane: "t1", Worktree: wt, Base: base,
		OSVCache: t.TempDir(), Serve: []string{"true"}, ServeURL: "http://127.0.0.1:8787", Image: "fake",
		Exec: fakeCage, RiskTags: []string{"auth"},
		Agent:    &readonlysession.Options{Session: session, BunBin: "/usr/bin/bun"},
		CageExec: func(string) (string, error) { return "", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Verdict != record.Pass {
		t.Fatalf("verdict = %s, findings = %+v", res.Verdict, res.Findings)
	}

	if out, err := exec.Command("sh", "-n", "-c", originScript).CombinedOutput(); err != nil {
		t.Fatalf("originCheck script failed sh -n: %v\n%s\nscript:\n%s", err, out, originScript)
	}
	if strings.Contains(originScript, "${") {
		t.Errorf("originCheck script still contains raw template interpolation:\n%s", originScript)
	}

	wantOriginProbes := []string{
		"-X POST", "'http://127.0.0.1:8787/admin/posts'",
		"-X PATCH", "'http://127.0.0.1:8787/posts/1'",
		"-X DELETE", "'http://127.0.0.1:8787/posts/1'",
		"'http://127.0.0.1:8787/sessions/1'",
		"'http://127.0.0.1:8787/todos'",
		"-X PUT", "'http://127.0.0.1:8787/api/todos/1'",
		"'http://127.0.0.1:8787/todos/1'",
	}
	for _, want := range wantOriginProbes {
		if !strings.Contains(originScript, want) {
			t.Errorf("originCheck script missing %q:\n%s", want, originScript)
		}
	}
	for _, bogus := range []string{"/dashboard", "/admin'", "/home"} {
		if strings.Contains(originScript, bogus) {
			t.Errorf("originCheck script leaked non-route %q:\n%s", bogus, originScript)
		}
	}
	if strings.Count(originScript, "'http://127.0.0.1:8787/admin/posts'") != 1 {
		t.Errorf("duplicate /admin/posts probe in script:\n%s", originScript)
	}

	wantAttackRoutes := []string{
		"GET /posts",
		"POST /admin/posts",
		"PATCH /posts/1",
		"DELETE /posts/1",
		"GET /healthz",
		"DELETE /sessions/1",
		"GET /todos",
		"POST /todos",
		"PUT /api/todos/1",
		"DELETE /todos/1",
	}
	if !slices.Equal(attackRoutes, wantAttackRoutes) {
		t.Fatalf("attack routes = %v, want %v", attackRoutes, wantAttackRoutes)
	}
}
