package mergepolicy_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/mergepolicy"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for rel, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func change(t *testing.T, base, changed map[string]string) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	write(t, dir, base)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	b := git(t, dir, "rev-parse", "HEAD")
	write(t, dir, changed)
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "change")
	return dir, b, git(t, dir, "rev-parse", "HEAD")
}

var allRules = []string{mergepolicy.DataLoss, mergepolicy.Auth, mergepolicy.Licence, mergepolicy.Delivery}

func rules(t *testing.T, base, changed map[string]string, tags ...string) []string {
	t.Helper()
	dir, b, c := change(t, base, changed)
	ms, err := mergepolicy.Evaluate(mergepolicy.Input{Worktree: dir, Base: b, Commit: c, Rules: allRules, RiskTags: tags})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range ms {
		out = append(out, m.Rule+"/"+m.Approver)
	}
	return out
}

func TestEachRuleMatchesWhatItGuardsAndNothingElse(t *testing.T) {
	pkg := map[string]string{"package.json": `{"dependencies":{"hono":"4"}}`, "package-lock.json": `{"packages":{"node_modules/hono":{"license":"MIT"}}}`}
	for name, c := range map[string]struct {
		base, changed map[string]string
		tags          []string
		want          string
	}{
		"additive migration": {nil, map[string]string{"migrations/0002_tags.sql": "CREATE TABLE tags (name TEXT);\nALTER TABLE posts ADD COLUMN tag TEXT;\n"}, nil, ""},
		"dropped column":     {nil, map[string]string{"migrations/0002_x.sql": "ALTER TABLE posts DROP COLUMN body;\n"}, nil, "data-loss/acceptor"},
		"deleted rows":       {nil, map[string]string{"migrations/0003_x.sql": "DELETE FROM posts WHERE draft = 1;\n"}, nil, "data-loss/acceptor"},
		"auth path":          {nil, map[string]string{"src/lib/session.ts": "export {}\n"}, nil, "auth/operator or listed approver"},
		"auth tag":           {nil, map[string]string{"src/index.tsx": "export {}\n"}, []string{"auth"}, "auth/operator or listed approver"},
		"GPL dependency": {pkg, map[string]string{"package.json": `{"dependencies":{"hono":"4","gplthing":"1"}}`,
			"package-lock.json": `{"packages":{"node_modules/hono":{"license":"MIT"},"node_modules/gplthing":{"license":"GPL-3.0"}}}`}, nil, "licence/operator or listed approver"},
		"MIT dependency": {pkg, map[string]string{"package.json": `{"dependencies":{"hono":"4","ok":"1"}}`,
			"package-lock.json": `{"packages":{"node_modules/hono":{"license":"MIT"},"node_modules/ok":{"license":"MIT"}}}`}, nil, ""},
		"delivery target": {map[string]string{".t12/product.json": `{"delivery":{"target":"cloudflare-workers"}}`},
			map[string]string{".t12/product.json": `{"delivery":{"target":"somewhere-else"}}`}, nil, "delivery/operator or listed approver"},
	} {
		if got := strings.Join(rules(t, c.base, c.changed, c.tags...), ","); got != c.want {
			t.Errorf("%s: matched %q, want %q", name, got, c.want)
		}
	}
}

func TestThePatchIDSurvivesARebaseOntoAnotherBase(t *testing.T) {
	dir, b, c := change(t, map[string]string{"a.txt": "a\n"}, map[string]string{"b.txt": "the change\n"})
	before, err := mergepolicy.PatchID(dir, b, c)
	if err != nil || before == "" {
		t.Fatalf("%q %v", before, err)
	}
	git(t, dir, "checkout", "-q", "-b", "other", b)
	write(t, dir, map[string]string{"c.txt": "someone else merged first\n"})
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "other lane")
	newBase := git(t, dir, "rev-parse", "HEAD")
	git(t, dir, "cherry-pick", c)
	after, err := mergepolicy.PatchID(dir, newBase, "HEAD")
	if err != nil || after != before {
		t.Fatalf("patch id %q after the rebase, %q before (%v)", after, before, err)
	}
	write(t, dir, map[string]string{"b.txt": "a different change\n"})
	git(t, dir, "commit", "-q", "-am", "edit")
	if changed, _ := mergepolicy.PatchID(dir, newBase, "HEAD"); changed == before {
		t.Fatal("a different change kept the patch id")
	}
}

func TestEveryPartWaitsForTheAcceptorWhenTheProductReviewsEveryPart(t *testing.T) {
	t.Parallel()
	dir, b, c := change(t, map[string]string{"src/page.ts": "a"}, map[string]string{"src/page.ts": "b"})
	for _, every := range []bool{false, true} {
		ms, err := mergepolicy.Evaluate(mergepolicy.Input{Worktree: dir, Base: b, Commit: c, Rules: allRules, EveryPart: every})
		if err != nil {
			t.Fatal(err)
		}
		if !every {
			if len(ms) != 0 {
				t.Fatalf("a plain change matched %+v", ms)
			}
			continue
		}
		if len(ms) != 1 || ms[0].Rule != mergepolicy.Review || ms[0].Approver != mergepolicy.ByAcceptor {
			t.Fatalf("a change under review matched %+v, want the review match for the acceptor", ms)
		}
	}
}
