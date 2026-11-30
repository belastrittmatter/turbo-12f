package ui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type startTarget struct {
	repoSlug   string
	projectDir string
	args       []string
}

func (s *Server) startRequest(w http.ResponseWriter, r *http.Request, v viewer) {
	sub, err := parseTurnSubmission(w, r)
	if err != nil {
		deny(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.startConversation(r.Context(), v, sub)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		s.writeActionResult(w, err)
		return
	}
	okJSON(w, fields{"id": id})
}

// startConversation is the factory's start path: it checks what the viewer may start, resolves the project and
// issues, and opens the conversation. The conversation page and the project board both start work through it.
func (s *Server) startConversation(ctx context.Context, v viewer, sub turnSubmission) (string, error) {
	if err := s.requireAI(v.User.Email); err != nil {
		return "", err
	}
	if sub.text == "" && len(sub.issues) == 0 && len(sub.images) == 0 {
		return "", badRequest("say what you want, attach an image, or enter a GitHub issue")
	}
	var agentOverride *project.RoleModel
	if sub.harness != "" || sub.model != "" || sub.thinking != "" {
		if !v.User.Operator {
			return "", forbid("only an Operator chooses the agent")
		}
		curAgent, _, err := s.agentSetting()
		if err != nil {
			return "", err
		}
		harness := cmp.Or(sub.harness, curAgent.Harness)
		model := sub.model
		if model == "" && sub.harness == "" {
			model = curAgent.Model
		}
		rm, aerr := validateRoleModel(harness, model, sub.thinking)
		if aerr != nil {
			return "", badRequest(aerr.Error())
		}
		agentOverride = &rm
	}
	st, err := s.Access.Read()
	if err != nil {
		return "", err
	}
	target, err := s.resolveStartTarget(st, v, sub)
	if err != nil {
		return "", err
	}
	fetchedIssues, singleIssueSnap, multiIssuesSnap, err := s.fetchStartIssues(sub.issues, target)
	if err != nil {
		return "", err
	}

	id := record.NewRequestID(time.Now())
	if s.Cloud != nil {
		paths, imgCleanup, err := stageUploadImages(sub.images)
		if err != nil {
			return "", err
		}
		if imgCleanup != nil {
			defer imgCleanup()
		}
		prodType := ""
		if target.projectDir != "" {
			if cfg, ok, _ := s.Cloud.ReadProjectConfig(s.Home, sub.project, target.repoSlug, ""); ok {
				prodType = cfg.Project.Type
			}
		}
		defBranch := ""
		for i := 0; i+1 < len(target.args); i++ {
			if target.args[i] == "--repo-branch" {
				defBranch = target.args[i+1]
			}
		}
		if err := s.Cloud.RunAsk(s.Home, CloudAskInput{
			RequestID:     id,
			Text:          sub.text,
			First:         true,
			By:            v.User.Email,
			Project:       sub.project,
			ProjectType:   prodType,
			Repository:    target.repoSlug,
			DefaultBranch: defBranch,
			Issues:        fetchedIssues,
			MaxIssues:     s.maxIssues(target.projectDir),
			Images:        paths,
			Agent:         agentOverride,
		}); err != nil {
			return "", badRequest(err.Error())
		}
		if sub.project == "" && target.repoSlug == "" {
			suggested := suggestRepoSlug(sub.text)
			_, _ = s.Home.Append(id, record.Event{Type: record.EvRepoNameSuggested, Detail: map[string]any{"name": suggested}})
		}
		return id, nil
	}
	args := append([]string{"ask", "--home", s.Home.Dir, "--by", v.User.Email}, target.args...)
	args, cleanup, err := s.stageStartInputs(id, sub, fetchedIssues, singleIssueSnap, multiIssuesSnap, args)
	if err != nil {
		return "", err
	}
	if err := s.startWithOptions(actionSlot(id).as(v.User.Email), "", jobSlot{}, cleanup, agentOverride, args...); err != nil {
		if cleanup != nil {
			cleanup()
		}
		if errors.Is(err, errDraining) || errors.Is(err, errBlocked) {
			return "", conflictErr(err)
		}
		return "", err
	}
	if err := s.waitForRequestStart(ctx, id); err != nil {
		return "", err
	}
	if sub.project == "" && target.repoSlug == "" {
		if suggested := repoSlugOf(sub.text); suggested != "" {
			_, _ = s.Home.Append(id, record.Event{Type: record.EvRepoNameSuggested, Detail: map[string]any{"name": suggested}})
		}
	}
	return id, nil
}

var slugStopWords = map[string]bool{
	"a": true, "an": true, "the": true, "my": true, "our": true, "for": true,
	"me": true, "i": true, "to": true, "of": true, "in": true, "on": true,
	"with": true, "and": true, "or": true, "build": true, "create": true,
	"make": true, "want": true, "need": true, "please": true, "would": true,
	"like": true, "new": true, "simple": true, "app": true, "site": true, "web": true,
}

// asciiFolds maps the accented letters people type (Vietnamese and Latin-1) to the ASCII letter a repository name
// uses, so "kỹ năng" slugs to "ky-nang" rather than to nothing.
var asciiFolds = func() map[rune]string {
	m := map[rune]string{'đ': "d", 'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o"}
	for letter, accented := range map[string]string{
		"a": "àáâãäåāăąảạấầẩẫậắằẳẵặ",
		"c": "çćč",
		"e": "èéêëēęěẻẽẹếềểễệ",
		"i": "ìíîïīỉĩị",
		"n": "ñńň",
		"o": "òóôõöōőỏọốồổỗộơớờởỡợ",
		"s": "śšş",
		"u": "ùúûüūůűủũụưứừửữự",
		"y": "ýÿỷỹỵỳ",
		"z": "źżž",
	} {
		for _, r := range accented {
			m[r] = letter
		}
	}
	return m
}()

func foldToASCII(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(raw) {
		if folded, ok := asciiFolds[r]; ok {
			b.WriteString(folded)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// repoSlugOf is a repository name from the first words of raw, or "" when nothing usable can be made of it.
func repoSlugOf(raw string) string {
	fields := strings.FieldsFunc(foldToASCII(raw), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	var parts []string
	for _, w := range fields {
		if slugStopWords[w] {
			continue
		}
		parts = append(parts, w)
		if len(parts) >= 4 {
			break
		}
	}
	if len(parts) == 0 {
		parts = fields[:min(len(fields), 3)]
	}
	slug := strings.Join(parts, "-")
	if len(slug) > 40 {
		slug = strings.TrimRight(slug[:40], "-")
	}
	if !slugRe.MatchString(slug) || record.ReservedProjectNames[slug] {
		return ""
	}
	return slug
}

// suggestRepoSlug is repoSlugOf with the placeholder name when nothing usable can be made of raw.
func suggestRepoSlug(raw string) string {
	return cmp.Or(repoSlugOf(raw), record.FallbackRepoName)
}

func (s *Server) resolveStartTarget(st access.State, v viewer, sub turnSubmission) (startTarget, error) {
	switch {
	case sub.repo != "":
		return s.resolveStartRepoTarget(st, v, sub.repo, sub.project)
	case sub.project == "":
		return startTarget{args: []string{"--draft"}}, nil
	default:
		return s.resolveStartProjectTarget(st, v, sub.project)
	}
}

func (s *Server) resolveStartRepoTarget(st access.State, v viewer, rawRepo, projectName string) (startTarget, error) {
	ref, err := ghrepo.ParseRepoRef(rawRepo)
	if err != nil {
		return startTarget{}, badRequest(err.Error())
	}
	checkRepoAccess := func(slug string) (string, error) {
		cp, known, ferr := s.Home.FindProjectByRepo(slug)
		if ferr != nil {
			return "", ferr
		}
		if projectName != "" && (!known || cp.Name != projectName) {
			return "", badRequest("choose either a connected project or a GitHub repository, not both")
		}
		if known {
			if cp.Archived {
				return "", conflictErr(errors.New("this project is archived; restore it before starting a new conversation"))
			}
			if level, ok := st.Level(v.User, cp.Name); !ok || !access.CanStart(level) {
				return "", forbid("you are not an Editor or client of " + cp.Name)
			}
			return cp.RepoDir, nil
		}
		// A repository nobody connected yet: whoever starts the conversation connects it. Their own GitHub
		// (below) proves they can read it, and the project lands in their team when the plan is confirmed.
		return "", nil
	}
	projectDir, err := checkRepoAccess(ref.Slug())
	if err != nil {
		return startTarget{}, err
	}
	calls, cerr := s.githubAs(v)
	if cerr != nil {
		return startTarget{}, conflictErr(cerr)
	}
	repoMeta, gerr := calls.repo(ref.Slug())
	if gerr != nil {
		return startTarget{}, &actionError{status: githubErrorStatus(gerr), err: gerr}
	}
	canonicalSlug := cmp.Or(strings.TrimSpace(repoMeta.FullName), ref.Slug())
	if !strings.EqualFold(canonicalSlug, ref.Slug()) {
		// GitHub redirected the name to another repository (a rename or transfer). The person asked for the
		// old name, so only a repository they may already start in is accepted under the new one; anything
		// else must be asked for by its own name.
		projectDir, err = checkRepoAccess(canonicalSlug)
		if err != nil {
			return startTarget{}, err
		}
		if projectDir == "" && !v.User.Operator {
			return startTarget{}, forbid(fmt.Sprintf("%s now lives at %s; ask for it by its new name", ref.Slug(), canonicalSlug))
		}
	}
	args := []string{"--repo", canonicalSlug}
	if b := strings.TrimSpace(repoMeta.DefaultBranch); b != "" {
		args = append(args, "--repo-branch", b)
	}
	return startTarget{repoSlug: canonicalSlug, projectDir: projectDir, args: args}, nil
}

func (s *Server) resolveStartProjectTarget(st access.State, v viewer, projectName string) (startTarget, error) {
	if level, ok := st.Level(v.User, projectName); !ok || !access.CanStart(level) {
		return startTarget{}, forbid("you are not an Editor or client of " + projectName)
	}
	projects, archived, err := s.allProjects()
	if err != nil {
		return startTarget{}, err
	}
	if _, isArchived := archived[projectName]; isArchived {
		return startTarget{}, conflictErr(errors.New("this project is archived; restore it before starting a new conversation"))
	}
	repo, ok := projects[projectName]
	if !ok {
		return startTarget{}, badRequest("no project " + projectName)
	}
	var repoSlug string
	if cp, ok, perr := s.Home.FindProjectByName(projectName); perr == nil && ok {
		repoSlug = cp.Repository
	}
	if s.Cloud != nil {
		return startTarget{repoSlug: repoSlug, projectDir: repo, args: []string{"--repo", repoSlug}}, nil
	}
	if !gitio.Exec.IsRepo(repo) {
		return startTarget{}, badRequest(fmt.Sprintf("project %s has no local Git repository; reconnect or initialize it first", projectName))
	}
	return startTarget{repoSlug: repoSlug, projectDir: repo, args: []string{"--project-dir", repo}}, nil
}

func (s *Server) fetchStartIssues(rawIssues []string, target startTarget) ([]ghissue.Issue, []byte, []byte, error) {
	refs, rerr := ghissue.ParseRefs(rawIssues, target.repoSlug, s.maxIssues(target.projectDir))
	if rerr != nil {
		return nil, nil, nil, badRequest(rerr.Error())
	}
	fetched := make([]ghissue.Issue, 0, len(refs))
	for _, ref := range refs {
		iss, ferr := s.readIssue(ref.String())
		if ferr != nil {
			return nil, nil, nil, &actionError{status: githubErrorStatus(ferr), err: ferr}
		}
		fetched = append(fetched, iss)
	}
	var singleSnap, multiSnap []byte
	var err error
	if len(fetched) == 1 {
		if singleSnap, err = fetched[0].SnapshotJSON(); err != nil {
			return nil, nil, nil, err
		}
	} else if len(fetched) >= 2 {
		if multiSnap, err = json.MarshalIndent(fetched, "", "  "); err != nil {
			return nil, nil, nil, err
		}
	}
	return fetched, singleSnap, multiSnap, nil
}

func (s *Server) stageStartInputs(id string, sub turnSubmission, fetched []ghissue.Issue, singleSnap, multiSnap []byte, args []string) ([]string, func(), error) {
	var cleanups []func()
	runCleanups := func() {
		for i := len(cleanups) - 1; i >= 0; i-- {
			cleanups[i]()
		}
	}
	paths, imgCleanup, err := stageUploadImages(sub.images)
	if err != nil {
		return nil, nil, err
	}
	if imgCleanup != nil {
		cleanups = append(cleanups, imgCleanup)
	}
	if len(fetched) == 1 {
		stagedPath, cleanStaged, serr := stageCommandBytes(s.stagingDir(), id+".issue.json", singleSnap)
		if serr != nil {
			runCleanups()
			return nil, nil, serr
		}
		cleanups = append(cleanups, cleanStaged)
		args = append(args, "--issue", fetched[0].Ref, "--issue-file", stagedPath)
	} else if len(fetched) >= 2 {
		stagedPath, cleanStaged, serr := stageCommandBytes(s.stagingDir(), id+".issues.json", multiSnap)
		if serr != nil {
			runCleanups()
			return nil, nil, serr
		}
		cleanups = append(cleanups, cleanStaged)
		for _, iss := range fetched {
			args = append(args, "--issue", iss.Ref)
		}
		args = append(args, "--issues-file", stagedPath)
	}
	args = append(args, "--id", id)
	for _, p := range paths {
		args = append(args, "--image", p)
	}
	if sub.text != "" {
		args = append(args, "--", sub.text)
	}
	var cleanup func()
	if len(cleanups) > 0 {
		cleanup = runCleanups
	}
	return args, cleanup, nil
}

func (s *Server) waitForRequestStart(ctx context.Context, id string) error {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, _, ok := s.Home.EventsStat(id); ok {
			return nil
		}
		if jb := s.jobs.get(id); !jb.running {
			if s.Home.RequestExists(id) {
				return nil
			}
			if jb.failed != "" {
				return badRequest(jb.failed)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return context.Canceled
		case <-deadline.C:
			return &actionError{status: http.StatusGatewayTimeout, err: errors.New("timed out waiting for the conversation to start")}
		case <-ticker.C:
		}
	}
}
