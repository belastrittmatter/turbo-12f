package unit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/cli"
	"github.com/huyle-gradion/turbo-12f/internal/model"
	"github.com/huyle-gradion/turbo-12f/internal/profile"
)

// A project commits its verify skill before the factory runs on it (D13): prepare and profile-check
// refuse a project without one, and a run records where the skill is and whether a formal skill exists.

func TestVsPrepareRefusesARepoWithoutAVerifySkillAndNamesTheFix(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	delete(e.git.files, verifySkillFile)
	e.refuses("no committed verify skill at .claude/skills/verify/SKILL.md")
	e.refuses("/create-verification-skill")
	e.untouched("demo-1")
}

func TestVsPrepareLooksForTheSkillAtTheProjectsRootNotTheRepoRoot(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	delete(e.git.files, "factory/"+verifySkillFile)
	e.refuses("no committed verify skill at factory/.claude/skills/verify/SKILL.md")
	e.untouched("demo-1")
	e.git.files["factory/"+verifySkillFile] = verifySkillText
	e.mustPrepare()
	if got := prepGet(e.run("demo-1"), "verify_skill", "path"); got != "factory/.claude/skills/verify" {
		t.Errorf("verify_skill.path = %v", got)
	}
}

func TestVsAProjectNotStartedNeedsNoVerifySkill(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	prepProjects(e)
	delete(e.git.files, "web/"+verifySkillFile)
	e.mustPrepare()
}

func TestVsAProfileKeyMovesTheSkillFolderUnderTheProjectsRoot(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setProfile(map[string]any{"verify_skill": "tools/drive"})
	e.refuses("no committed verify skill at tools/drive/SKILL.md")
	e.git.files["tools/drive/SKILL.md"] = verifySkillText
	e.mustPrepare()
	if got := prepGet(e.run("demo-1"), "verify_skill", "path"); got != "tools/drive" {
		t.Errorf("verify_skill.path = %v", got)
	}
}

func TestVsATaskCannotMoveTheVerifySkill(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.setTask(map[string]any{"verify_skill": "docs"})
	e.refuses("verify_skill belongs in .t12/project.json")
}

func TestVsARunRecordsThatTheProjectHasNoFormalSkill(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.files[".claude/skills/notes/model/README.md"] = "a model folder without a SKILL.md is no skill"
	e.mustPrepare()
	run := e.run("demo-1")
	if prepGet(run, "verify_skill", "formal") != "none" {
		t.Errorf("verify_skill = %v, want formal none", run["verify_skill"])
	}
	events, err := model.ReadEvents(model.EventsPath(e.home, "demo-1"), "demo-1")
	if err != nil || len(events) != 1 || prepGet(events[0], "detail", "formal") != "none" || prepGet(events[0], "detail", "verify_skill") != ".claude/skills/verify" {
		t.Errorf("the prepared event %v (%v) does not say where the skill is and that formal is none", events, err)
	}
}

func TestVsASiblingSkillWithAModelFolderIsTheFormalSkill(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.files[".claude/skills/run-chain/SKILL.md"] = verifySkillText
	e.git.files[".claude/skills/run-chain/model/Chain.tla"] = "x"
	e.git.files[".claude/skills/other/SKILL.md"] = verifySkillText
	e.mustPrepare()
	if got := prepGet(e.run("demo-1"), "verify_skill", "formal"); got != ".claude/skills/run-chain" {
		t.Errorf("formal = %v, want the skill that holds a model/ folder", got)
	}
}

func TestVsTheVerifySkillItselfIsNeverItsOwnFormalSkill(t *testing.T) {
	t.Parallel()
	e := newPrep(t)
	e.git.files[".claude/skills/verify/model/Chain.tla"] = "x"
	e.mustPrepare()
	if got := prepGet(e.run("demo-1"), "verify_skill", "formal"); got != "none" {
		t.Errorf("formal = %v", got)
	}
}

func TestVsVerifySkillDirIsUnderTheFolderAllTheProjectsPathsShare(t *testing.T) {
	t.Parallel()
	p := profParse(t, "")
	for _, c := range []struct {
		paths []string
		want  string
	}{
		{nil, ".claude/skills/verify"},
		{[]string{"factory/**"}, "factory/.claude/skills/verify"},
		{[]string{"apps/web/**/*.ts", "apps/web/package.json"}, "apps/web/.claude/skills/verify"},
		{[]string{"app.py", "tests/**"}, ".claude/skills/verify"},
		{[]string{"**"}, ".claude/skills/verify"},
	} {
		if got := p.VerifySkillDir(c.paths); got != c.want {
			t.Errorf("VerifySkillDir(%v) = %q, want %q", c.paths, got, c.want)
		}
	}
}

func TestVsTheVerifySkillKeyMustStayInsideTheProject(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{`"../skills"`, `"/abs"`, `""`, `".git/skills"`} {
		profParseRefused(t, profDoc(`"verify_skill": `+bad), "verify_skill must be a relative path")
	}
	if got := profParse(t, profDoc()).VerifySkill; got != profile.DefaultVerifySkill {
		t.Errorf("default verify_skill %q", got)
	}
}

// ---- profile-check ----

func writeRepoFile(t *testing.T, repo, name, text string) {
	t.Helper()
	path := filepath.Join(repo, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const vsProjects = `{"version": 3, "projects": {
  "web": {"paths": ["web/**"], "tiers": {"unit": {"command": ["true"], "globs": ["web/t/**"]}}},
  "later": {"paths": ["later/**"]}}}`

// committedSkills is a git that holds exactly these files at HEAD.
func committedSkills(files map[string]string) cli.Deps {
	g := newFakeGit("")
	g.files = files
	return cli.Deps{Git: g}
}

func TestVsProfileCheckRefusesAStartedProjectWithoutASkillAndNamesIt(t *testing.T) {
	t.Parallel()
	repo := profileCheckRepo(t, vsProjects)
	code, _, errOut := t12deps(committedSkills(nil), "profile-check", "--repo", repo)
	if code != 1 || !strings.Contains(errOut, "web: the project has no committed verify skill at web/.claude/skills/verify/SKILL.md") ||
		!strings.Contains(errOut, "/create-verification-skill") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

func TestVsProfileCheckRefusesASkillThatIsOnDiskButNotCommitted(t *testing.T) {
	t.Parallel()
	repo := profileCheckRepo(t, vsProjects)
	writeRepoFile(t, repo, "web/"+verifySkillFile, verifySkillText)
	code, _, errOut := t12deps(committedSkills(nil), "profile-check", "--repo", repo)
	if code != 1 || !strings.Contains(errOut, "web: the project has no committed verify skill") {
		t.Fatalf("exit %d, stderr %q: an untracked or ignored SKILL.md is not committed", code, errOut)
	}
}

func TestVsProfileCheckPassesOnceTheSkillIsThereAndSaysWhetherAFormalSkillExists(t *testing.T) {
	t.Parallel()
	repo := profileCheckRepo(t, vsProjects)
	files := map[string]string{"web/" + verifySkillFile: verifySkillText}
	code, out, errOut := t12deps(committedSkills(files), "profile-check", "--repo", repo)
	if code != 0 || !strings.Contains(out, "web: verify skill web/.claude/skills/verify; formal: none") || strings.Contains(out, "later:") {
		t.Fatalf("exit %d, stdout %q, stderr %q: a project that is not started is not checked", code, out, errOut)
	}
	files["web/.claude/skills/ui-model/SKILL.md"] = verifySkillText
	files["web/.claude/skills/ui-model/model/Ui.tla"] = "x"
	if _, out, _ := t12deps(committedSkills(files), "profile-check", "--repo", repo); !strings.Contains(out, "formal: web/.claude/skills/ui-model") {
		t.Errorf("stdout %q does not name the formal skill", out)
	}
}

func TestVsProfileCheckOfAProfileWithoutProjectsWantsTheSkillAtTheRepoRoot(t *testing.T) {
	t.Parallel()
	repo := profileCheckRepo(t, `{"version": 3, "tiers": {"unit": {"command": ["true"], "globs": ["t/**"]}}}`)
	code, _, errOut := t12deps(committedSkills(nil), "profile-check", "--repo", repo)
	if code != 1 || !strings.Contains(errOut, "repo: the project has no committed verify skill at .claude/skills/verify/SKILL.md") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}
