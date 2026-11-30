package rolecontext_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func loadDraft(t *testing.T, h record.Home, res rolecontext.Result) spec.Change {
	t.Helper()
	root := t.TempDir()
	dst := filepath.Join(root, filepath.FromSlash(spec.ChangeDir(res.ChangeID)))
	scope := record.RequestScope(res.Request)
	names, err := h.ListFiles(scope, rolecontext.DraftPrefix)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 {
		t.Fatalf("request %s has no draft files", res.Request)
	}
	files, err := h.ReadFiles(scope, names)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		target := filepath.Join(dst, filepath.FromSlash(strings.TrimPrefix(name, rolecontext.DraftPrefix+"/")))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, files[name], 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := spec.Load(root, res.ChangeID)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestStartAsksOnlyForMissingMustHaves(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	res, err := rolecontext.Start(h, "r-1", request, f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Ready {
		t.Fatal("a draft with one must-have is ready")
	}
	want := []string{"users", "pages", "core_journey", "look", "out_of_scope"}
	if strings.Join(res.Missing, ",") != strings.Join(want, ",") {
		t.Fatalf("missing %v", res.Missing)
	}
	if len(res.Questions) != 5 {
		t.Fatalf("questions %+v", res.Questions)
	}
	for i, q := range res.Questions {
		if q.MustHave != want[i] || q.Text == "" || q.Why == "" {
			t.Errorf("question %d: %+v", i, q)
		}
	}
	for _, w := range []string{"You want a blog", "To start, I still need:", "Who will read the blog"} {
		if !strings.Contains(res.Message, w) {
			t.Errorf("message lacks %q:\n%s", w, res.Message)
		}
	}
	if res.ChangeID != "bakery-blog" || res.Turn != 1 {
		t.Fatalf("result %+v", res)
	}
	if res.Plain == "" || res.SRS == "" {
		t.Errorf("the result lacks the plain view (%d bytes) or the SRS (%d bytes)", len(res.Plain), len(res.SRS))
	}
	for _, name := range []string{"plain.md", "srs.md", "specs/posts/spec.md"} {
		if data, err := h.ReadFile(record.RequestScope("r-1"), rolecontext.DraftPrefix+"/"+name); err != nil || len(data) == 0 {
			t.Errorf("draft file %s missing: %v", name, err)
		}
	}
	gate, err := rolecontext.Gate(h, "r-1")
	if err != nil || !gate.Open || !strings.Contains(gate.Reason, "users") {
		t.Fatalf("gate %+v %v", gate, err)
	}
	if problems := h.Verify("r-1"); len(problems) != 0 {
		t.Fatalf("verify: %v", problems)
	}
	if ls := spec.Lint(loadDraft(t, h, res)); len(ls) != 0 {
		t.Fatalf("lint: %v", ls)
	}
}

func TestStartRecordsEventsDecisionsAndReport(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	types := eventTypes(t, h, "r-1")
	if types[0] != record.EvRequestOpened || count(types, record.EvInput) != 1 || count(types, record.EvQuestion) != 5 ||
		count(types, record.EvSpecWritten) != 1 || count(types, record.EvDecision) != 2 || count(types, record.EvRoleReport) != 1 {
		t.Fatalf("events %v", types)
	}
	ds, err := h.Decisions("r-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(ds) != 2 {
		t.Fatalf("decisions %+v", ds)
	}
	for _, d := range ds {
		if d.Kind != "decided-for-you" || !d.DecidedForYou || !d.Changeable || d.By != "factory:context-creator" || d.Reason == "" || len(d.Options) < 2 || d.Options[0] != d.Choice {
			t.Errorf("decision %+v", d)
		}
	}
	if ds[0].ID != "dy-rss" || ds[1].ID != "dy-performance-html" {
		t.Errorf("ids %s %s", ds[0].ID, ds[1].ID)
	}
	reports, err := h.Reports("r-1")
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports %v %v", reports, err)
	}
	r := reports[0]
	if r.Role != "context-creator" || r.Step != "turn-1" || r.Verdict != record.Pass || r.Stub || r.Cost.Harness != "omp" || r.Cost.USD != 0.01 || r.Cost.Tokens != 150 {
		t.Errorf("report %+v", r)
	}
	if len(r.NotDone) != 5 || !strings.Contains(r.NotDone[0], "Users") {
		t.Errorf("not done %v", r.NotDone)
	}
	st, err := h.Status("r-1")
	if err != nil || st.State != "asking" || st.SpentUSD != 0.01 || st.Title != request {
		t.Fatalf("status %+v %v", st, err)
	}
}

func TestPromptIsSmallAndCarriesTheCatalogue(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	p := f.specs[0].Prompt
	if len(p) > 9000 {
		t.Errorf("first prompt is %d bytes", len(p))
	}
	for _, w := range []string{request, "stack |", "rss |", "goal: not given", "context_turn"} {
		if !strings.Contains(p, w) {
			t.Errorf("prompt lacks %q", w)
		}
	}
	if len(f.specs[0].HostTools) != 1 || f.specs[0].HostTools[0]["name"] != rolecontext.ToolName {
		t.Errorf("host tools %v", f.specs[0].HostTools)
	}
}

func TestAgyHarnessGetsASchemaAndAGuardedHome(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("")); err != nil {
		t.Fatal(err)
	}
	spec := f.specs[0]
	joined := strings.Join(spec.Argv, " ")
	for _, w := range []string{"agy", "--json-schema", "--model gemini-4-neon", "--effort medium", "--output-format stream-json"} {
		if !strings.Contains(joined, w) {
			t.Errorf("argv lacks %q: %s", w, joined)
		}
	}
	reps, err := h.Reports("r-1")
	if err != nil || len(reps) != 1 || reps[0].Cost.Thinking != "medium" {
		t.Fatalf("reports = %+v (%v), want thinking medium", reps, err)
	}
	sess, err := h.Sessions("r-1")
	if err != nil || len(sess) != 1 || sess[0].Detail["model"] != "gemini-4-neon" {
		t.Fatalf("sessions = %+v (%v), want model gemini-4-neon", sess, err)
	}
	hCombined := newHome(t)
	fCombined := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	optsCombined := fCombined.opts("")
	baseSession := optsCombined.Session
	optsCombined.Session = func(spec omprpc.Spec) omprpc.Outcome {
		out := baseSession(spec)
		out.Usage = []omprpc.ModelUsage{{Model: "gemini-4-neon-high", Input: 100, Output: 50}}
		return out
	}
	if _, err := rolecontext.Start(hCombined, "r-1", request, optsCombined); err != nil {
		t.Fatal(err)
	}
	combReps, err := hCombined.Reports("r-1")
	if err != nil || len(combReps) != 1 || combReps[0].Cost.Model != "gemini-4-neon" || combReps[0].Cost.Thinking != "medium" {
		t.Fatalf("combined usage report = %+v (%v), want gemini-4-neon + medium", combReps, err)
	}
	env := strings.Join(spec.Env, "\n")
	if !strings.Contains(env, "T12_ROLE_KIND=context-creator") || !strings.Contains(env, "HOME=") {
		t.Errorf("env lacks the guard settings")
	}
	if len(spec.HostTools) != 0 {
		t.Errorf("agy session mounts host tools: %v", spec.HostTools)
	}
}

func TestAgyContextCreatorForwardsAuthEnvOnlyWhenConfigured(t *testing.T) {
	envMap := func(kvs []string) map[string]string {
		out := map[string]string{}
		for _, kv := range kvs {
			k, v, _ := strings.Cut(kv, "=")
			out[k] = v
		}
		return out
	}

	realHome := t.TempDir()
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{"modelProvider":"gemini"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	opts := f.opts("agy")
	opts.RealHome = realHome
	opts.Environ = []string{
		"PATH=/usr/bin",
		"GITHUB_TOKEN=gh-secret",
		"SSH_CONNECTION=1.2.3.4 22 5.6.7.8 22",
		"GEMINI_API_KEY=gem-secret",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=true",
		"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
	}
	if _, err := rolecontext.Start(h, "r-1", request, opts); err != nil {
		t.Fatal(err)
	}
	got := envMap(f.specs[0].Env)
	if got["HOME"] == "" || got["HOME"] == realHome {
		t.Fatalf("expected isolated HOME, got %q", got["HOME"])
	}
	if strings.HasPrefix(got["HOME"], h.Dir) {
		t.Fatalf("expected temp HOME outside request home %q, got %q", h.Dir, got["HOME"])
	}
	if _, err := os.Lstat(got["HOME"]); !os.IsNotExist(err) {
		t.Errorf("expected temp HOME %q to be deleted after Start, got err=%v", got["HOME"], err)
	}
	for _, path := range requestFilePaths(t, h, "r-1") {
		if strings.Contains(path, "agy-home") {
			t.Errorf("unexpected agy-home among the request's files: %s", path)
		}
	}
	for _, stripped := range []string{"GITHUB_TOKEN", "SSH_CONNECTION"} {
		if _, leaked := got[stripped]; leaked {
			t.Errorf("%s leaked into context agy env", stripped)
		}
	}
	for k, want := range map[string]string{
		"GEMINI_API_KEY":                 "gem-secret",
		"GOOGLE_GEMINI_BASE_URL":         "https://gem.test",
		"AGY_ADC_AUTH":                   "true",
		"GOOGLE_APPLICATION_CREDENTIALS": "/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT":     "qp-1",
		"GOOGLE_CLOUD_LOCATION":          "us-central1",
	} {
		if got[k] != want {
			t.Errorf("configured context env[%s] = %q, want %q", k, got[k], want)
		}
	}

	hUn := newHome(t)
	fUn := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	optsUn := fUn.opts("agy")
	optsUn.RealHome = t.TempDir()
	optsUn.Environ = []string{
		"PATH=/usr/bin",
		"GITHUB_TOKEN=gh-secret",
		"SSH_CONNECTION=1.2.3.4 22 5.6.7.8 22",
		"GEMINI_API_KEY=gem-secret",
		"GOOGLE_GEMINI_BASE_URL=https://gem.test",
		"AGY_ADC_AUTH=false",
		"GOOGLE_APPLICATION_CREDENTIALS=/adc.json",
		"GOOGLE_CLOUD_QUOTA_PROJECT=qp-1",
		"GOOGLE_CLOUD_LOCATION=us-central1",
	}
	if _, err := rolecontext.Start(hUn, "r-2", request, optsUn); err != nil {
		t.Fatal(err)
	}
	gotUn := envMap(fUn.specs[0].Env)
	if gotUn["HOME"] == "" {
		t.Fatal("unconfigured context run missing HOME")
	}
	for _, key := range []string{
		"GEMINI_API_KEY", "GOOGLE_GEMINI_BASE_URL", "AGY_ADC_AUTH",
		"GOOGLE_APPLICATION_CREDENTIALS", "GOOGLE_CLOUD_QUOTA_PROJECT", "GOOGLE_CLOUD_LOCATION",
		"GITHUB_TOKEN", "SSH_CONNECTION",
	} {
		if _, leaked := gotUn[key]; leaked {
			t.Errorf("unconfigured context env leaked %s", key)
		}
	}
}

func TestRefusedCallsTellTheModelWhy(t *testing.T) {
	cases := []struct {
		name string
		edit func(map[string]any)
		want string
	}{
		{"invented quote", withMustHaves(t, `{"users": {"text": "Customers", "quote": "my customers love scones"}}`), "not in what the person said"},
		{"unknown default", set("defaults_used", []any{"moon-base"}), "not an entry of the catalogue"},
		{"missing change", func(m map[string]any) { delete(m, "change") }, "change: is required"},
		{"lint", func(m map[string]any) {
			cp := m["change"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)
			cp["requirements"].([]any)[0].(map[string]any)["text"] = "The blog lists posts."
		}, "must say SHALL"},
		{"banned word in plain view", func(m map[string]any) {
			cp := m["change"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)
			cp["requirements"].([]any)[0].(map[string]any)["text"] = "The blog SHALL list every post on its own branch."
		}, "must not use branch"},
		{"decision outside defaults_used", set("defaults_used", []any{"rss"}), "missing from defaults_used"},
		{"refused and given", func(m map[string]any) {
			m["refused"] = []any{"goal", "users"}
			withMustHaves(t, `{"users": {"text": "x", "quote": "I want a blog"}}`)(m)
		}, "both refused and must_haves"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHome(t)
			f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, tc.edit), args(t, turn1)}}}
			if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
				t.Fatal(err)
			}
			first := f.messages[0][0]
			if !strings.Contains(first, tc.want) {
				t.Fatalf("first refusal %q lacks %q", first, tc.want)
			}
			if f.messages[0][1] != "accepted" {
				t.Fatalf("the corrected call was refused: %q", f.messages[0][1])
			}
		})
	}
}

func TestABannedWordThePersonUsedIsAllowed(t *testing.T) {
	t.Parallel()
	h := newHome(t)
	owned := func(m map[string]any) {
		cp := m["change"].(map[string]any)["capabilities"].([]any)[0].(map[string]any)
		cp["requirements"].([]any)[0].(map[string]any)["text"] = "The blog SHALL list every post on its own branch."
	}
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, owned)}}}
	if _, err := rolecontext.Start(h, "r-1", request+", with a post for every branch of the bakery", f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	if got := f.messages[0]; len(got) != 1 || got[0] != "accepted" {
		t.Fatalf("the word the person used was refused: %q", got)
	}
}

func TestARoundShowsOnlyItsQuestionsWithTheirSuggestions(t *testing.T) {
	h := newHome(t)
	extra := func(m map[string]any) {
		m["questions"] = []any{
			map[string]any{"must_have": "users", "text": "Who reads your blog, and who writes?", "recommended": "Customers read, I write"},
			map[string]any{"must_have": "goal", "text": "What is the blog for?"},
			map[string]any{"must_have": "pages", "text": "How should the home page look?", "recommended": "Home page: the newest post large at the top"},
			map[string]any{"must_have": "pages", "text": "How should a post page look?", "recommended": "Post page: the title, the date, then the text"},
		}
	}
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, extra)}}}
	res, err := rolecontext.Start(h, "r-1", request, f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	keys := make([]string, len(res.Questions))
	for i, q := range res.Questions {
		keys[i] = q.MustHave
	}
	if strings.Join(keys, ",") != "users,pages,pages" {
		t.Fatalf("questions %+v", res.Questions)
	}
	if q := res.Questions[0]; q.Text != "Who reads your blog, and who writes?" || q.Recommended != "Customers read, I write" {
		t.Errorf("users question %+v", q)
	}
	if res.Questions[1].Why == "" || res.Questions[2].Why != "" {
		t.Errorf("the reason for pages is not given once: %+v", res.Questions[1:])
	}
	for _, w := range []string{"My suggestion: Customers read, I write", "My suggestion: Post page: the title, the date, then the text", "Say yes to take my suggestions"} {
		if !strings.Contains(res.Message, w) {
			t.Errorf("message lacks %q:\n%s", w, res.Message)
		}
	}
	if strings.Contains(res.Message, "What is the blog for?") {
		t.Errorf("a question about a given must-have was shown:\n%s", res.Message)
	}
}

func completeConversation(t *testing.T, h record.Home, req string) (*fakeHarness, rolecontext.Result) {
	t.Helper()
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}, {args(t, turn1, withMustHaves(t, turn2Musts), set("message", "Thank you. The plan is ready for you to read."))}}}
	if _, err := rolecontext.Start(h, req, request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	res, err := rolecontext.Answer(h, req, answerText, f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	return f, res
}

func TestAnswerClosesTheGate(t *testing.T) {
	h := newHome(t)
	f, res := completeConversation(t, h, "r-1")
	if !res.Ready || len(res.Missing) != 0 || len(res.Questions) != 0 || res.Turn != 2 {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(res.Message, "The plan is ready. Read it in plain words in") || strings.Contains(res.Message, "To start, I still need") {
		t.Errorf("message %s", res.Message)
	}
	types := eventTypes(t, h, "r-1")
	if count(types, record.EvInput) != 2 || count(types, record.EvSpecWritten) != 2 || count(types, record.EvQuestion) != 5 || count(types, record.EvDecision) != 2 || count(types, record.EvRoleReport) != 2 {
		t.Fatalf("events %v", types)
	}
	if len(f.gate) != 0 {
		t.Fatalf("unexpected spec gate sessions %v", f.gate)
	}
	p := f.specs[1].Prompt
	for _, w := range []string{"## The conversation so far", "Person (turn 1): " + request, "You (turn 1):", answerText, "## Last turn's questions", "- look: How should the blog look and feel?", "Your earlier draft", "BLOG-REQ-001"} {
		if !strings.Contains(p, w) {
			t.Errorf("turn 2 prompt lacks %q", w)
		}
	}
	gate, err := rolecontext.Gate(h, "r-1")
	if err != nil || gate.Open {
		t.Fatalf("gate %+v %v", gate, err)
	}
	if problems := h.Verify("r-1"); len(problems) != 0 {
		t.Fatalf("verify: %v", problems)
	}
	draft := loadDraft(t, h, res)
	if len(draft.MustHaves.Missing()) != 0 || len(draft.Decisions) != 2 {
		t.Fatalf("draft %+v", draft)
	}
}

func TestConfirmRefusesWhileTheGateIsOpen(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	repo := projectRepo(t, "staging")
	_, err := rolecontext.Confirm(h, "r-1", "Rosa", repo)
	if err == nil || !strings.Contains(err.Error(), "still needed from the person: users, pages and what each shows, core journey, how it looks, what is explicitly out") {
		t.Fatalf("err %v", err)
	}
	if ds, _ := h.Decisions("r-1"); len(ds) != 2 {
		t.Errorf("a confirm decision was written: %+v", ds)
	}
	if _, err := os.Stat(filepath.Join(repo, "openspec")); err == nil {
		t.Error("spec files were written")
	}
	if st, _ := h.Status("r-1"); st.State != "asking" {
		t.Errorf("state %s", st.State)
	}
}

func TestConfirmNeedsAnAcceptorAndADraft(t *testing.T) {
	h := newHome(t)
	if _, err := rolecontext.Confirm(h, "r-1", "Rosa", t.TempDir()); err == nil {
		t.Error("confirmed a request without a conversation")
	}
	completeConversation(t, h, "r-2")
	if _, err := rolecontext.Confirm(h, "r-2", "  ", t.TempDir()); err == nil {
		t.Error("confirmed with no name")
	}
}

func testConfirm(t *testing.T, checkedOut string) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	h := newHome(t)
	_, res := completeConversation(t, h, "r-1")
	repo := projectRepo(t, checkedOut)
	mainBefore := git(t, repo, "rev-parse", "main")

	out, err := rolecontext.Confirm(h, "r-1", "Rosa", repo)
	if err != nil {
		t.Fatal(err)
	}
	if out.ChangeID != "bakery-blog" || out.Commit == "" || out.Already || out.CatalogueVersion != 3 || out.Decision != "confirm-bakery-blog" {
		t.Fatalf("result %+v", out)
	}
	if got := git(t, repo, "rev-parse", "staging"); got != out.Commit {
		t.Fatalf("staging is %s, commit %s", got, out.Commit)
	}
	if git(t, repo, "rev-parse", "main") != mainBefore {
		t.Error("main moved")
	}
	subject := git(t, repo, "log", "-1", "--format=%s", "staging")
	if subject != "spec(r-1): A blog for the bakery" {
		t.Errorf("subject %q", subject)
	}
	if parent := git(t, repo, "rev-parse", "staging^"); parent != mainBefore {
		t.Errorf("parent %s", parent)
	}
	body := git(t, repo, "log", "-1", "--format=%b", "staging")
	if !strings.Contains(body, "Confirmed by: Rosa") || !strings.Contains(body, "Catalogue: web-blog version 3, sha256 ") {
		t.Errorf("body %q", body)
	}
	for _, f := range []string{"proposal.md", "srs.md", "plain.md", "glossary.md", "decisions.md", "specs/posts/spec.md", "specs/quality/spec.md"} {
		git(t, repo, "cat-file", "-e", "staging:openspec/changes/bakery-blog/"+f)
	}
	if status := git(t, repo, "status", "--porcelain"); status != "" {
		t.Errorf("the project repo is dirty:\n%s", status)
	}
	if checkedOut == "staging" {
		if got := git(t, repo, "diff", "--stat", "staging", "--", "openspec"); got != "" {
			t.Errorf("working tree differs from staging: %s", got)
		}
	} else if _, err := os.Stat(filepath.Join(repo, "openspec")); err == nil {
		t.Error("the spec files appeared in the working tree of main")
	}

	ds, err := h.Decisions("r-1")
	if err != nil {
		t.Fatal(err)
	}
	var confirm *record.Decision
	for i := range ds {
		if ds[i].Kind == "confirm" {
			confirm = &ds[i]
		}
	}
	if confirm == nil || confirm.By != "person:Rosa" || confirm.Choice != "confirm" || !strings.Contains(confirm.Reason, "catalogue web-blog version 3 (sha256 ") {
		t.Fatalf("confirm decision %+v", confirm)
	}
	types := eventTypes(t, h, "r-1")
	if count(types, record.EvConfirmed) != 1 || count(types, record.EvSpecWritten) != 3 {
		t.Fatalf("events %v", types)
	}
	if st, _ := h.Status("r-1"); st.State != "confirmed" {
		t.Errorf("state %s", st.State)
	}
	if problems := h.Verify("r-1"); len(problems) != 0 {
		t.Fatalf("verify: %v", problems)
	}
	loaded, err := spec.Load(repoCheckout(t, repo), "bakery-blog")
	if err != nil {
		t.Fatal(err)
	}
	if len(spec.Lint(loaded)) != 0 || len(loaded.MustHaves.Missing()) != 0 {
		t.Errorf("the committed change is not the confirmed draft: %+v", spec.Lint(loaded))
	}
	if !strings.Contains(res.Message, "plain") {
		t.Errorf("message %q", res.Message)
	}

	again, err := rolecontext.Confirm(h, "r-1", "Someone else", repo)
	if err != nil || !again.Already || again.Commit != out.Commit {
		t.Fatalf("second confirm %+v %v", again, err)
	}
	if git(t, repo, "rev-parse", "staging") != out.Commit {
		t.Error("the second confirm committed")
	}
	if _, err := rolecontext.Answer(h, "r-1", "one more thing", rolecontext.Options{Harness: "omp"}); err == nil {
		t.Error("answered a confirmed request")
	}
}

// A conversation confirmed into a repo that was lost (the cloud runner's scratch disk) is confirmed again into the new
// repo: the spec lands on its staging branch instead of being reported as already done.
func TestConfirmAgainIntoANewRepoCommitsTheSpecThere(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_SYSTEM", "/dev/null")
	h := newHome(t)
	completeConversation(t, h, "r-1")
	if _, err := rolecontext.Confirm(h, "r-1", "Rosa", projectRepo(t, "main")); err != nil {
		t.Fatal(err)
	}
	fresh := projectRepo(t, "main")
	again, err := rolecontext.Confirm(h, "r-1", "Rosa", fresh)
	if err != nil || again.Already || again.Commit == "" {
		t.Fatalf("confirm into the new repo %+v %v", again, err)
	}
	if got := git(t, fresh, "rev-parse", "staging"); got != again.Commit {
		t.Fatalf("staging is %s, commit %s", got, again.Commit)
	}
	git(t, fresh, "cat-file", "-e", "staging:openspec/changes/bakery-blog/proposal.md")
	if third, err := rolecontext.Confirm(h, "r-1", "Rosa", fresh); err != nil || !third.Already {
		t.Fatalf("third confirm %+v %v", third, err)
	}
	if problems := h.Verify("r-1"); len(problems) != 0 {
		t.Fatalf("verify: %v", problems)
	}
}

func repoCheckout(t *testing.T, repo string) string {
	t.Helper()
	dir := t.TempDir()
	git(t, repo, "worktree", "add", "--detach", filepath.Join(dir, "w"), "staging")
	return filepath.Join(dir, "w")
}

func TestConfirmCommitsOnStagingWhenMainIsCheckedOut(t *testing.T) { testConfirm(t, "main") }

func TestConfirmCommitsOnStagingWhenStagingIsCheckedOut(t *testing.T) { testConfirm(t, "staging") }

func TestConfirmNeedsAStagingBranch(t *testing.T) {
	h := newHome(t)
	completeConversation(t, h, "r-1")
	repo := projectRepo(t, "main")
	git(t, repo, "branch", "-D", "staging")
	if _, err := rolecontext.Confirm(h, "r-1", "Rosa", repo); err == nil || !strings.Contains(err.Error(), "no staging branch") {
		t.Fatalf("err %v", err)
	}
	if st, _ := h.Status("r-1"); st.State == "confirmed" {
		t.Error("confirmed without a commit")
	}
}

func TestRefusingAMustHaveKeepsTheGateOpen(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{
		{args(t, turn1)},
		{args(t, turn1, withMustHaves(t, `{"users": {"text": "Customers", "quote": "my customers"}}`), set("refused", []any{"core_journey"}))},
		{args(t, turn1, withMustHaves(t, `{"users": {"text": "Customers", "quote": "my customers"}}`))},
	}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	res, err := rolecontext.Answer(h, "r-1", "my customers read it, and you decide the rest", f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Ready || strings.Join(res.Refused, ",") != "core_journey,out_of_scope" {
		t.Fatalf("result %+v", res)
	}
	if strings.Join(res.Missing, ",") != "core_journey,out_of_scope" {
		t.Fatalf("missing %v", res.Missing)
	}
	for _, w := range []string{`I cannot decide "core journey" for you`, `I cannot decide "what is explicitly out" for you`, "Without it the project does not start."} {
		if !strings.Contains(res.Message, w) {
			t.Errorf("message lacks %q:\n%s", w, res.Message)
		}
	}
	plain := res.Plain
	for _, w := range []string{"A home page with the newest posts first", "Calm and editorial"} {
		if !strings.Contains(string(plain), w) {
			t.Errorf("the handed-back pages and look did not take the recommendation %q:\n%s", w, plain)
		}
	}
	if _, err := rolecontext.Confirm(h, "r-1", "Rosa", projectRepo(t, "staging")); err == nil {
		t.Fatal("confirmed after a refusal")
	}
	reports, _ := h.Reports("r-1")
	last := reports[len(reports)-1]
	declined := 0
	for _, n := range last.NotDone {
		if strings.HasPrefix(n, "The person declined to give") {
			declined++
		}
	}
	if declined != 2 {
		t.Errorf("not done %v", last.NotDone)
	}
	evs, _ := h.Events("r-1")
	refusedQuestions := 0
	for _, e := range evs {
		if e.Type == record.EvQuestion && e.Detail["refused"] == true {
			refusedQuestions++
		}
	}
	if refusedQuestions != 2 {
		t.Errorf("refused question events: %d", refusedQuestions)
	}
	if ds, _ := h.Decisions("r-1"); len(ds) != 2 {
		t.Errorf("a must-have was decided for the person: %+v", ds)
	}
}

func TestDecideItAndDecideThemForMeHandBackLikeDecideForMe(t *testing.T) {
	for _, phrase := range []string{"Decide it for me.", "Decide them for me"} {
		t.Run(phrase, func(t *testing.T) {
			h := newHome(t)
			asked := func(m map[string]any) {
				m["questions"] = []any{
					map[string]any{"must_have": "users", "text": "Who uses it?", "recommended": "Solo builders"},
					map[string]any{"must_have": "pages", "text": "Which pages?", "recommended": "Home page with tasks"},
				}
			}
			f := &fakeHarness{t: t, turns: [][]map[string]any{
				{args(t, turn1, asked)},
				{args(t, turn1)},
			}}
			if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
				t.Fatal(err)
			}
			res, err := rolecontext.Answer(h, "r-1", phrase, f.opts("omp"))
			if err != nil {
				t.Fatal(err)
			}
			if res.Ready || strings.Join(res.Refused, ",") != "users" {
				t.Fatalf("refused = %v, ready = %v", res.Refused, res.Ready)
			}
			plain := res.Plain
			if !strings.Contains(string(plain), "Home page with tasks") {
				t.Fatalf("pages suggestion was not accepted on %q:\n%s", phrase, plain)
			}
		})
	}
}

func TestRefusingSuggestedMustHavesExplainsConfirmationAndAcceptsYes(t *testing.T) {
	h := newHome(t)
	turn1Asked := func(m map[string]any) {
		m["questions"] = []any{
			map[string]any{"must_have": "users", "text": "Who uses it?", "recommended": "Solo builders and team leads"},
			map[string]any{"must_have": "look", "text": "How should it look?", "recommended": "Calm and focused layout"},
			map[string]any{"must_have": "out_of_scope", "text": "What is out?", "recommended": "No billing or native mobile apps"},
		}
	}
	turn2WithRemaining := func(m map[string]any) {
		m["must_haves"].(map[string]any)["pages"] = map[string]any{"text": "Home page", "quote": "I want a blog for my bakery"}
		m["must_haves"].(map[string]any)["core_journey"] = map[string]any{"text": "Read posts", "quote": "I want a blog for my bakery"}
		m["refused"] = []any{"users", "out_of_scope"}
		m["questions"] = []any{
			map[string]any{"must_have": "users", "text": "Who uses it?", "recommended": "Solo builders and team leads"},
			map[string]any{"must_have": "out_of_scope", "text": "What is out?", "recommended": "No billing or native mobile apps"},
		}
	}
	turn3Ready := args(t, turn1, withMustHaves(t, `{
		"users": {"text": "Solo builders and team leads", "quote": "yes"},
		"pages": {"text": "Home page", "quote": "I want a blog for my bakery"},
		"core_journey": {"text": "Read posts", "quote": "I want a blog for my bakery"},
		"look": {"text": "Calm and focused layout", "quote": "Decide for me"},
		"out_of_scope": {"text": "No billing or native mobile apps", "quote": "yes"}
	}`), set("message", "Thank you. Here is the plan."))
	f := &fakeHarness{t: t, turns: [][]map[string]any{
		{args(t, turn1, turn1Asked)},
		{args(t, turn1, turn2WithRemaining)},
		{turn3Ready},
	}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	res, err := rolecontext.Answer(h, "r-1", "Decide for me.", f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Ready || strings.Join(res.Refused, ",") != "users,out_of_scope" {
		t.Fatalf("result = %+v", res)
	}
	for _, want := range []string{
		`I cannot decide "users" for you without your OK.`,
		`Accept suggestions`,
		`My suggestion: Solo builders and team leads`,
		`My suggestion: No billing or native mobile apps`,
		`Say yes to take my suggestions`,
	} {
		if !strings.Contains(res.Message, want) {
			t.Errorf("message lacks %q:\n%s", want, res.Message)
		}
	}
	if res, err = rolecontext.Answer(h, "r-1", "yes", f.opts("omp")); err != nil || !res.Ready {
		t.Fatalf("yes did not finish the plan: %+v, err=%v", res, err)
	}
}

func TestViewExposesCanDecideAndHasSuggestionsAcrossStates(t *testing.T) {
	t.Run("delegable to suggested-only to ready", func(t *testing.T) {
		h := newHome(t)
		turn1Asked := func(m map[string]any) {
			m["questions"] = []any{
				map[string]any{"must_have": "users", "text": "Who uses it?", "recommended": "Solo builders"},
				map[string]any{"must_have": "look", "text": "How should it look?", "recommended": "Calm and focused"},
				map[string]any{"must_have": "out_of_scope", "text": "What is out?", "recommended": "No billing"},
			}
		}
		turn2OmittedQuestions := func(m map[string]any) {
			m["must_haves"].(map[string]any)["pages"] = map[string]any{"text": "Home page", "quote": "I want a blog for my bakery"}
			m["must_haves"].(map[string]any)["core_journey"] = map[string]any{"text": "Read posts", "quote": "I want a blog for my bakery"}
			m["refused"] = []any{"users", "out_of_scope"}
		}
		turn3Ready := args(t, turn1, withMustHaves(t, `{
			"users": {"text": "Solo builders", "quote": "yes"},
			"pages": {"text": "Home page", "quote": "I want a blog for my bakery"},
			"core_journey": {"text": "Read posts", "quote": "I want a blog for my bakery"},
			"look": {"text": "Calm and focused", "quote": "Decide for me"},
			"out_of_scope": {"text": "No billing", "quote": "yes"}
		}`), set("message", "Thank you. Here is the plan."))
		f := &fakeHarness{t: t, turns: [][]map[string]any{
			{args(t, turn1, turn1Asked)},
			{args(t, turn1, turn2OmittedQuestions)},
			{turn3Ready},
		}}
		if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		v, err := rolecontext.View(h, "r-1")
		if err != nil || !v.CanDecide || !v.HasSuggestions {
			t.Fatalf("after turn 1: view = %+v, err = %v", v, err)
		}
		if _, err := rolecontext.Answer(h, "r-1", "Decide for me.", f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		v, err = rolecontext.View(h, "r-1")
		if err != nil || v.CanDecide || !v.HasSuggestions {
			t.Fatalf("after hand-back with only suggested non-delegable must-haves: view = %+v, err = %v", v, err)
		}
		if _, err := rolecontext.Answer(h, "r-1", "yes", f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		v, err = rolecontext.View(h, "r-1")
		if err != nil || v.CanDecide || v.HasSuggestions || v.Gate.Open {
			t.Fatalf("after ready plan: view = %+v, err = %v", v, err)
		}
	})

	t.Run("non-delegable without suggestions", func(t *testing.T) {
		h := newHome(t)
		onlyUsers := func(m map[string]any) {
			m["must_haves"].(map[string]any)["pages"] = map[string]any{"text": "Home page", "quote": "I want a blog for my bakery"}
			m["must_haves"].(map[string]any)["core_journey"] = map[string]any{"text": "Read posts", "quote": "I want a blog for my bakery"}
			m["must_haves"].(map[string]any)["look"] = map[string]any{"text": "Warm look", "quote": "I want a blog for my bakery"}
			m["must_haves"].(map[string]any)["out_of_scope"] = map[string]any{"text": "No shop", "quote": "I want a blog for my bakery"}
			m["questions"] = []any{map[string]any{"must_have": "users", "text": "Who uses it?"}}
		}
		f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1, onlyUsers)}}}
		if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		v, err := rolecontext.View(h, "r-1")
		if err != nil || v.CanDecide || v.HasSuggestions || !v.Gate.Open {
			t.Fatalf("non-delegable without suggestions: view = %+v, err = %v", v, err)
		}
	})

	t.Run("open point allows deciding", func(t *testing.T) {
		h := newHome(t)
		ready := args(t, turn1, withMustHaves(t, turn2Musts), set("message", "Thank you. Here is the draft."))
		withOP := args(t, turn1, withMustHaves(t, turn2Musts), set("questions", []any{
			map[string]any{"must_have": rolecontext.OpenPoint, "text": "How many posts?", "recommended": "10 posts"},
		}))
		f := &fakeHarness{t: t, turns: [][]map[string]any{
			{args(t, turn1)},
			{withOP},
			{ready},
		}}
		if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		if _, err := rolecontext.Answer(h, "r-1", answerText, f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		v, err := rolecontext.View(h, "r-1")
		if err != nil || !v.CanDecide || !v.HasSuggestions {
			t.Fatalf("with open point: view = %+v, err = %v", v, err)
		}
		if _, err := rolecontext.Answer(h, "r-1", "10 posts", f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		v, err = rolecontext.View(h, "r-1")
		if err != nil || v.CanDecide || v.HasSuggestions || v.Gate.Open {
			t.Fatalf("after resolving open point: view = %+v, err = %v", v, err)
		}
	})
}

func TestYouDecideOnADefaultRecordsTheDecision(t *testing.T) {
	h := newHome(t)
	noDefaults := set("defaults_used", []any{"rss"})
	f := &fakeHarness{t: t, turns: [][]map[string]any{
		{args(t, turn1, noDefaults, func(m map[string]any) {
			cp := m["change"].(map[string]any)["capabilities"].([]any)
			cp[1].(map[string]any)["requirements"].([]any)[0].(map[string]any)["decision"] = "rss"
		})},
		{args(t, turn1)},
	}}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err != nil {
		t.Fatal(err)
	}
	res, err := rolecontext.Answer(h, "r-1", "I don't care about the page speed, you decide", f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	ds, _ := h.Decisions("r-1")
	byID := map[string]record.Decision{}
	for _, d := range ds {
		byID[d.ID] = d
	}
	if len(ds) != 2 {
		t.Fatalf("decisions %+v", ds)
	}
	d := byID["dy-performance-html"]
	if !d.DecidedForYou || !d.Changeable || d.Kind != "decided-for-you" || !strings.Contains(d.Reason, "You asked us to decide") || !strings.Contains(d.Reason, "I don't care about the page speed") {
		t.Errorf("decision %+v", d)
	}
	if strings.Contains(byID["dy-rss"].Reason, "You asked us to decide") {
		t.Errorf("the earlier decision was rewritten: %+v", byID["dy-rss"])
	}
	if len(res.Decisions) != 2 {
		t.Errorf("decisions %v", res.Decisions)
	}
	if gate, _ := rolecontext.Gate(h, "r-1"); !gate.Open {
		t.Error("the gate closed")
	}
}

func TestDecisionsAreNotDuplicatedByLaterTurns(t *testing.T) {
	h := newHome(t)
	completeConversation(t, h, "r-1")
	evs, _ := h.Events("r-1")
	n := 0
	for _, e := range evs {
		if e.Type == record.EvDecision {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("decision events %d", n)
	}
}

func TestAFailedSessionCanBeRerunWithoutNewWords(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}, failWith: "agy exited 1 before finishing"}
	_, err := rolecontext.Start(h, "r-1", request, f.opts("omp"))
	if err == nil || !strings.Contains(err.Error(), "agy exited 1") {
		t.Fatalf("err %v", err)
	}
	reports, _ := h.Reports("r-1")
	if len(reports) != 1 || reports[0].Verdict != record.Blocked || reports[0].Next == "" {
		t.Fatalf("reports %+v", reports)
	}
	if gate, err := rolecontext.Gate(h, "r-1"); err != nil || !gate.Open {
		t.Fatalf("gate %+v %v", gate, err)
	}
	if _, err := rolecontext.Start(h, "r-1", request, f.opts("omp")); err == nil {
		t.Error("Start accepted a conversation that already began")
	}

	f.failWith = ""
	f.specs = nil
	f.turns = [][]map[string]any{{args(t, turn1)}}
	res, err := rolecontext.Answer(h, "r-1", "", f.opts("omp"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Turn != 1 || len(res.Questions) != 5 {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(f.specs[0].Prompt, request) {
		t.Error("the re-run lost the person's words")
	}
	types := eventTypes(t, h, "r-1")
	if count(types, record.EvInput) != 1 {
		t.Errorf("the input was logged again: %v", types)
	}
	if _, err := rolecontext.Answer(h, "r-1", "", f.opts("omp")); err == nil {
		t.Error("an empty answer ran a turn with nothing pending")
	}
}

func TestRejectedOutcomeIsAnError(t *testing.T) {
	h := newHome(t)
	bad := args(t, turn1, set("defaults_used", []any{"moon-base"}))
	f := &fakeHarness{t: t, turns: [][]map[string]any{{bad, bad, bad}}}
	_, err := rolecontext.Start(h, "r-1", request, f.opts("omp"))
	if err == nil || !strings.Contains(err.Error(), omprpc.StatusRejected) || !strings.Contains(err.Error(), "moon-base") {
		t.Fatalf("err %v", err)
	}
	if ds, _ := h.Decisions("r-1"); len(ds) != 0 {
		t.Errorf("decisions from a rejected answer: %+v", ds)
	}
}

func TestStartNeedsWordsAndAnAnswerNeedsAStart(t *testing.T) {
	h := newHome(t)
	f := &fakeHarness{t: t}
	if _, err := rolecontext.Start(h, "r-1", "  ", f.opts("omp")); err == nil {
		t.Error("started with no words")
	}
	if _, err := rolecontext.Answer(h, "r-9", "hello", f.opts("omp")); err == nil {
		t.Error("answered a request that does not exist")
	}
	if _, err := rolecontext.Start(h, "r-1", request, rolecontext.Options{Harness: "gpt"}); err == nil || !strings.Contains(err.Error(), "unknown harness") {
		t.Errorf("err %v", err)
	}
}

func TestAgyContextCreatorCleansTempHomeOnPrepareError(t *testing.T) {
	isolatedTmp := filepath.Join(t.TempDir(), "tmp")
	if err := os.MkdirAll(isolatedTmp, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", isolatedTmp)

	realHome := filepath.Join(t.TempDir(), "real-home")
	cliDir := filepath.Join(realHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(cliDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "antigravity-oauth-token"), []byte("secret-tok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliDir, "settings.json"), []byte(`{invalid`), 0o600); err != nil {
		t.Fatal(err)
	}

	h := newHome(t)
	f := &fakeHarness{t: t, turns: [][]map[string]any{{args(t, turn1)}}}
	opts := f.opts("agy")
	opts.RealHome = realHome
	opts.Environ = []string{"PATH=/usr/bin", "GEMINI_API_KEY=gem-secret"}
	if _, err := rolecontext.Start(h, "r-err", request, opts); err == nil {
		t.Fatal("expected error on malformed settings.json with GEMINI_API_KEY")
	}
	entries, err := os.ReadDir(isolatedTmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("left temp dirs behind on error: %v", entries)
	}
	for _, path := range requestFilePaths(t, h, "r-err") {
		if strings.Contains(path, "agy-home") {
			t.Errorf("unexpected agy-home among the request's files: %s", path)
		}
	}
}

func TestContextCreatorRefusesTechnicalJargonQuestionsUnlessUserMentionedIt(t *testing.T) {
	t.Run("refuses unrequested framework question", func(t *testing.T) {
		h := newHome(t)
		jargonCall := args(t, turn1, set("questions", []any{
			map[string]any{
				"must_have":   "users",
				"text":        "Should we build the frontend with React and Vite?",
				"recommended": "Use React and Vite",
			},
		}))
		plainCall := args(t, turn1)
		f := &fakeHarness{t: t, turns: [][]map[string]any{{jargonCall, plainCall}}}
		if _, err := rolecontext.Start(h, "r-jargon", request, f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		if len(f.messages[0]) < 2 || !strings.Contains(f.messages[0][0], "technical tool") || f.messages[0][1] != "accepted" {
			t.Fatalf("expected technical jargon refusal then acceptance, got %q", f.messages[0])
		}
	})

	t.Run("allows technical term when user mentioned it", func(t *testing.T) {
		h := newHome(t)
		reactQ := args(t, turn1, set("questions", []any{
			map[string]any{
				"must_have":   "users",
				"text":        "Who uses your React bakery dashboard?",
				"recommended": "Bakery owners and customers",
			},
		}))
		f := &fakeHarness{t: t, turns: [][]map[string]any{{reactQ}}}
		if _, err := rolecontext.Start(h, "r-react", "I want a blog for my bakery built with React", f.opts("omp")); err != nil {
			t.Fatal(err)
		}
		if len(f.messages[0]) != 1 || f.messages[0][0] != "accepted" {
			t.Fatalf("expected acceptance when user mentioned React, got %q", f.messages[0])
		}
	})
}
