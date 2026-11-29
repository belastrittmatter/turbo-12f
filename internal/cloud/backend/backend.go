package backend

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/llm"
	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

type Backend struct {
	Client       *ghapi.Client
	Environment  string
	StateRepo    string
	StateBranch  string
	WorkflowRepo string
	WorkflowFile string
	WorkflowRef  string
	GitHubOwner  string
	AllowedRepos []string
	LLMConfig    llm.Config
	AskMode      string
	AgyOAuth     bool
}

func (b *Backend) checkRepoAllowed(repoSlug string) error {
	repoSlug = strings.TrimSpace(repoSlug)
	if len(b.AllowedRepos) == 0 || repoSlug == "" {
		return nil
	}
	lower := strings.ToLower(repoSlug)
	for _, pat := range b.AllowedRepos {
		p := strings.ToLower(strings.TrimSpace(pat))
		if p == "" {
			continue
		}
		if matched, err := filepath.Match(p, lower); err == nil && matched {
			return nil
		}
		if strings.HasSuffix(p, "/*") && strings.HasPrefix(lower, strings.TrimSuffix(p, "*")) {
			return nil
		}
	}
	envName := cmp.Or(strings.TrimSpace(b.Environment), "cloud")
	return fmt.Errorf("%w: repository %s is not allowed in %s environment (allowed: %s)", devops.ErrBadInput, repoSlug, envName, strings.Join(b.AllowedRepos, ", "))
}

func (b *Backend) GitHubOwnerName() string {
	return strings.TrimSpace(b.GitHubOwner)
}

func (b *Backend) workflowFile() string {
	return cmp.Or(strings.TrimSpace(b.WorkflowFile), "t12-worker.yml")
}

func (b *Backend) workflowRef() string {
	return cmp.Or(strings.TrimSpace(b.WorkflowRef), "main")
}

func (b *Backend) hasGeminiKey() bool {
	cfg := llm.ResolveConfig(b.LLMConfig)
	return strings.TrimSpace(os.Getenv("GEMINI_API_KEY")) != "" || (cfg.Provider == "gemini" && cfg.APIKey != "")
}

func (b *Backend) hasAnthropicKey() bool {
	cfg := llm.ResolveConfig(b.LLMConfig)
	return strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")) != "" || (cfg.Provider == "anthropic" && cfg.APIKey != "")
}

func (b *Backend) agyOAuthEnabled() bool {
	return b.AgyOAuth || strings.EqualFold(strings.TrimSpace(b.AskMode), "worker")
}

func (b *Backend) useWorkerForAsk(agent *project.RoleModel) bool {
	mode := strings.TrimSpace(b.AskMode)
	if strings.EqualFold(mode, "worker") {
		return true
	}
	if strings.EqualFold(mode, "direct") {
		return false
	}
	if agent != nil && agent.Harness == "agy" && !b.hasGeminiKey() && b.agyOAuthEnabled() {
		return true
	}
	cfg := b.llmConfig(agent)
	if cfg.APIKey == "" && (b.agyOAuthEnabled() || strings.TrimSpace(b.WorkflowRepo) != "") {
		return true
	}
	return false
}

func resolveAskHarness(agent *project.RoleModel) string {
	if agent != nil && strings.TrimSpace(agent.Harness) != "" {
		return strings.TrimSpace(agent.Harness)
	}
	return project.HostRoleModel().Harness
}

func (b *Backend) llmConfig(agent *project.RoleModel) llm.Config {
	cfg := b.LLMConfig
	if agent != nil {
		switch agent.Harness {
		case "claude", "omp":
			if strings.Contains(agent.Model, "claude") || agent.Harness == "claude" {
				cfg.Provider = "anthropic"
			}
			if agent.Model != "" {
				cfg.Model = strings.TrimPrefix(agent.Model, "anthropic/")
			}
		case "agy":
			cfg.Provider = "gemini"
			if strings.HasPrefix(agent.Model, "gemini-2.") {
				cfg.Model = agent.Model
			}
		}
		if agent.Thinking != "" {
			cfg.Thinking = agent.Thinking
		}
	}
	return llm.ResolveConfig(cfg)
}

func (b *Backend) RunAsk(home record.Home, in ui.CloudAskInput) error {
	if b.useWorkerForAsk(in.Agent) {
		relImgs, err := StageTaskImages(home.Dir, in.RequestID, in.Images)
		if err != nil {
			return err
		}
		if in.First {
			openOpts := rolecontext.Options{
				Person:        in.By,
				ProjectType:   in.ProjectType,
				Repository:    in.Repository,
				DefaultBranch: in.DefaultBranch,
				Issues:        in.Issues,
				MaxIssues:     in.MaxIssues,
				Images:        in.Images,
				Harness:       resolveAskHarness(in.Agent),
			}
			if err := rolecontext.Open(home, in.RequestID, in.Text, openOpts); err != nil {
				return err
			}
			task := AskTask{
				Kind:          "start",
				RequestID:     in.RequestID,
				Text:          in.Text,
				By:            in.By,
				Project:       in.Project,
				ProjectType:   in.ProjectType,
				Repository:    in.Repository,
				DefaultBranch: in.DefaultBranch,
				Issues:        in.Issues,
				MaxIssues:     in.MaxIssues,
				Images:        relImgs,
				Agent:         in.Agent,
			}
			if err := SaveAskTask(home.Dir, in.RequestID, task); err != nil {
				return err
			}
			return b.Dispatch(home, in.RequestID, in.RequestID, "ask", in.Project, in.Repository, in.By, nil)
		}
		task := AskTask{
			Kind:       "answer",
			RequestID:  in.RequestID,
			Text:       in.Text,
			By:         in.By,
			Project:    in.Project,
			Repository: in.Repository,
			Images:     relImgs,
			Agent:      in.Agent,
		}
		if err := SaveAskTask(home.Dir, in.RequestID, task); err != nil {
			return err
		}
		return b.Dispatch(home, in.RequestID, in.RequestID, "answer", in.Project, in.Repository, in.By, nil)
	}
	cfg := b.llmConfig(in.Agent)
	opts := rolecontext.Options{
		Person:        in.By,
		ProjectType:   in.ProjectType,
		Repository:    in.Repository,
		DefaultBranch: in.DefaultBranch,
		Issues:        in.Issues,
		MaxIssues:     in.MaxIssues,
		Images:        in.Images,
		DirectSession: true,
		Session:       llm.NewSession(cfg),
		Timeout:       50 * time.Second,
	}
	if cfg.Provider == "anthropic" {
		opts.Harness = rolecontext.HarnessClaude
	} else {
		opts.Harness = rolecontext.HarnessAgy
	}
	opts.Model = cfg.Model
	if in.First {
		_, err := rolecontext.Start(home, in.RequestID, in.Text, opts)
		return err
	}
	_, err := rolecontext.Answer(home, in.RequestID, in.Text, opts)
	return err
}

func (b *Backend) UpdateIssues(home record.Home, reqID string, issues []ghissue.Issue, note, by, repoSlug string, maxIssues int) error {
	if b.useWorkerForAsk(nil) {
		task := AskTask{
			Kind:       "issues",
			RequestID:  reqID,
			Issues:     issues,
			Note:       note,
			By:         by,
			Repository: repoSlug,
			MaxIssues:  maxIssues,
		}
		if err := SaveAskTask(home.Dir, reqID, task); err != nil {
			return err
		}
		return b.Dispatch(home, reqID, reqID, "issues", "", repoSlug, by, nil)
	}
	cfg := b.llmConfig(nil)
	opts := rolecontext.Options{
		Person:        by,
		Repository:    repoSlug,
		MaxIssues:     maxIssues,
		DirectSession: true,
		Session:       llm.NewSession(cfg),
		Timeout:       50 * time.Second,
	}
	if cfg.Provider == "anthropic" {
		opts.Harness = rolecontext.HarnessClaude
	} else {
		opts.Harness = rolecontext.HarnessAgy
	}
	opts.Model = cfg.Model
	_, err := rolecontext.UpdateIssues(home, reqID, issues, note, opts)
	return err
}

func (b *Backend) Dispatch(home record.Home, slotKey, reqID, action, projectName, repoSlug, actor string, extra map[string]string) error {
	if b.Client == nil || strings.TrimSpace(b.WorkflowRepo) == "" {
		return errors.New("T12_WORKFLOW_REPO and GITHUB_TOKEN must be configured to dispatch cloud worker runs")
	}
	if err := b.checkRepoAllowed(repoSlug); err != nil {
		return err
	}
	if prev, ok, err := LoadJob(home.Dir, slotKey); err == nil && ok && prev.IsRunning() {
		return errors.New("the factory is still working on the last action for this conversation; wait for it")
	}
	now := time.Now().Unix()
	rec := JobRecord{
		Key:        slotKey,
		RequestID:  reqID,
		Action:     action,
		Project:    projectName,
		Repository: repoSlug,
		Actor:      actor,
		Status:     "queued",
		StartedAt:  now,
		UpdatedAt:  now,
		Lines:      []string{"Queued GitHub Actions cloud worker (" + action + ")"},
	}
	if err := SaveJob(home.Dir, rec); err != nil {
		return err
	}
	inputs := map[string]string{
		"action":       action,
		"request_id":   reqID,
		"project":      projectName,
		"repository":   repoSlug,
		"acceptor":     actor,
		"job_key":      slotKey,
		"args_json":    encodeExtraJSON(extra),
		"state_repo":   strings.TrimSpace(b.StateRepo),
		"state_branch": cmp.Or(strings.TrimSpace(b.StateBranch), "main"),
		"environment":  cmp.Or(strings.TrimSpace(b.Environment), "production"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := b.Client.DispatchWorkflow(ctx, b.WorkflowRepo, b.workflowFile(), b.workflowRef(), inputs); err != nil {
		rec.Status = "completed"
		rec.Conclusion = "failure"
		rec.EndedAt = time.Now().Unix()
		rec.Error = err.Error()
		_ = SaveJob(home.Dir, rec)
		return err
	}
	return nil
}

func (b *Backend) JobStatus(home record.Home, slotKey string) (ui.CloudJobStatus, bool) {
	rec, ok, err := LoadJob(home.Dir, slotKey)
	if err != nil || !ok {
		return ui.CloudJobStatus{}, false
	}
	if rec.IsRunning() && time.Now().Unix()-rec.UpdatedAt > 5 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		b.refreshJobRun(ctx, home, &rec)
		cancel()
	}
	out := ui.CloudJobStatus{
		Key:       rec.Key,
		Action:    rec.Action,
		Running:   rec.IsRunning(),
		Failed:    rec.Error,
		StartedAt: rec.StartedAt,
		Lines:     rec.Lines,
	}
	if rec.Paused != nil {
		out.Paused = &ui.HaltViewExport{Job: rec.Paused.Job, By: rec.Paused.By, At: rec.Paused.At}
	}
	if rec.Stopped != nil {
		out.Stopped = &ui.HaltViewExport{Job: rec.Stopped.Job, By: rec.Stopped.By, At: rec.Stopped.At}
	}
	return out, true
}

func (b *Backend) CancelJob(home record.Home, slotKey string, paused bool, by string) error {
	rec, ok, err := LoadJob(home.Dir, slotKey)
	if err != nil || !ok || !rec.IsRunning() {
		return errors.New("the factory is not working on this conversation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b.refreshJobRun(ctx, home, &rec)
	if rec.RunID > 0 && b.Client != nil && b.WorkflowRepo != "" {
		_ = b.Client.CancelWorkflowRun(ctx, b.WorkflowRepo, rec.RunID)
	}
	now := time.Now().Unix()
	h := &HaltRecord{Job: rec.Action, By: by, At: now}
	if paused {
		rec.Paused = h
	} else {
		rec.Stopped = h
	}
	rec.Status = "completed"
	rec.Conclusion = "cancelled"
	rec.EndedAt = now
	return SaveJob(home.Dir, rec)
}

func projectCacheDir(homeDir, slug string) string {
	return filepath.Join(homeDir, "projects", slug)
}

type projectMetaCache struct {
	StagingTree string `json:"staging_tree,omitempty"`
	UpdatedAt   int64  `json:"updated_at,omitempty"`
}

func WriteProjectSnapshot(homeDir, slug string, prodJSON, prefsJSON []byte, stagingTree string) error {
	dir := projectCacheDir(homeDir, slug)
	if err := store.MkdirPrivate(dir); err != nil {
		return err
	}
	if len(prodJSON) > 0 {
		if err := store.AtomicWrite(filepath.Join(dir, "config.json"), prodJSON, 0o600); err != nil {
			return err
		}
	}
	if len(prefsJSON) > 0 {
		if err := store.AtomicWrite(filepath.Join(dir, "preferences.json"), prefsJSON, 0o600); err != nil {
			return err
		}
	}
	if stagingTree != "" {
		if err := store.SaveJSON(filepath.Join(dir, "meta.json"), projectMetaCache{
			StagingTree: stagingTree,
			UpdatedAt:   time.Now().Unix(),
		}); err != nil {
			return err
		}
	}
	return nil
}

// configAt reads the project config of a GitHub repository at ref: ConfigPath, else the legacy path.
func (b *Backend) configAt(ctx context.Context, repoSlug, ref string) ([]byte, bool, error) {
	data, ok, err := b.Client.GetFileContent(ctx, repoSlug, project.ConfigPath, ref)
	if err != nil || ok {
		return data, ok, err
	}
	return b.Client.GetFileContent(ctx, repoSlug, project.LegacyConfigPath, ref)
}

func (b *Backend) ReadProjectConfig(home record.Home, projectName, repoSlug, branch string) (project.Config, bool, error) {
	dir := projectCacheDir(home.Dir, projectName)
	pj, err1 := os.ReadFile(filepath.Join(dir, "config.json"))
	pr, err2 := os.ReadFile(filepath.Join(dir, "preferences.json"))
	if err1 == nil && err2 == nil {
		cfg, problems := project.Parse(pj, pr)
		if len(problems) == 0 {
			return cfg, true, nil
		}
	}
	if b.Client == nil || repoSlug == "" {
		return project.Config{}, false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ref := cmp.Or(branch, project.DefaultStagingBranch)
	pj, ok1, err := b.configAt(ctx, repoSlug, ref)
	if err != nil {
		return project.Config{}, false, err
	}
	if !ok1 && ref != project.DefaultMainBranch {
		pj, ok1, err = b.configAt(ctx, repoSlug, project.DefaultMainBranch)
		if err != nil {
			return project.Config{}, false, err
		}
		if ok1 {
			ref = project.DefaultMainBranch
		}
	}
	if !ok1 {
		return project.Config{}, false, nil
	}
	pr, ok2, err := b.Client.GetFileContent(ctx, repoSlug, project.PreferencesPath, ref)
	if err != nil {
		return project.Config{}, false, err
	}
	if !ok2 {
		return project.Config{}, false, nil
	}
	cfg, problems := project.Parse(pj, pr)
	if len(problems) > 0 {
		return project.Config{}, false, fmt.Errorf("project config invalid: %s", strings.Join(problems, "; "))
	}
	_ = WriteProjectSnapshot(home.Dir, projectName, pj, pr, "")
	return cfg, true, nil
}

func (b *Backend) StagingTree(ctx context.Context, home record.Home, projectName, repoSlug, branch string) (string, error) {
	var meta projectMetaCache
	if err := store.LoadJSON(filepath.Join(projectCacheDir(home.Dir, projectName), "meta.json"), &meta); err == nil && meta.StagingTree != "" {
		return meta.StagingTree, nil
	}
	if b.Client == nil || repoSlug == "" {
		return "", nil
	}
	sha, ok, err := b.Client.GetRef(ctx, repoSlug, cmp.Or(branch, project.DefaultStagingBranch))
	if err != nil || !ok {
		return "", err
	}
	tree, err := b.Client.GetCommitTree(ctx, repoSlug, sha)
	if err != nil {
		return "", err
	}
	_ = WriteProjectSnapshot(home.Dir, projectName, nil, nil, tree)
	return tree, nil
}

func (b *Backend) ConnectProject(home record.Home, meta ghrepo.Repo, slug, projectType, actor string) (devops.ConnectResult, error) {
	if err := devops.ValidateOptionalSlug(slug); err != nil {
		return devops.ConnectResult{}, err
	}
	if err := devops.ValidateProjectType(projectType); err != nil {
		return devops.ConnectResult{}, err
	}
	repoSlug := cmp.Or(strings.TrimSpace(meta.FullName), slug)
	if err := b.checkRepoAllowed(repoSlug); err != nil {
		return devops.ConnectResult{}, err
	}
	if slug == "" {
		existing := map[string]string{}
		if list, err := home.ConnectedProjects(); err == nil {
			for _, cp := range list {
				if cp.Name != "" {
					existing[cp.Name] = cp.Repository
				}
			}
		}
		slug = project.SlugForRepo(meta.Owner, meta.Name, existing, record.ReservedProjectNames)
	}
	defaultBranch := cmp.Or(meta.DefaultBranch, project.DefaultMainBranch)
	stagingBranch := project.DefaultStagingBranch
	pType := cmp.Or(projectType, "web-app")
	var stack string
	adopted := false

	if cfg, ok, err := b.ReadProjectConfig(home, slug, repoSlug, stagingBranch); err == nil && ok {
		adopted = true
		pType = cmp.Or(cfg.Project.Type, pType)
		stack = cfg.Project.Stack
		stagingBranch = cmp.Or(cfg.Project.Branches.Staging, stagingBranch)
		defaultBranch = cmp.Or(cfg.Project.Branches.Main, defaultBranch)
	}
	repoDir := record.ProjectDir(home.Dir, slug)
	cp := record.ConnectedProject{
		Name:          slug,
		RepoDir:       repoDir,
		Repository:    repoSlug,
		DefaultBranch: defaultBranch,
		StagingBranch: stagingBranch,
		ConnectedBy:   actor,
	}
	if err := home.RegisterProject(cp); err != nil {
		return devops.ConnectResult{}, err
	}
	if !adopted {
		_ = b.Dispatch(home, "p:"+slug, "", "connect", slug, repoSlug, actor, map[string]string{
			"project_type":   pType,
			"default_branch": defaultBranch,
		})
	}
	return devops.ConnectResult{
		Slug:          slug,
		RepoDir:       repoDir,
		Repository:    repoSlug,
		DefaultBranch: defaultBranch,
		StagingBranch: stagingBranch,
		Adopted:       adopted,
		ProjectType:   pType,
		Stack:         stack,
	}, nil
}

func (b *Backend) InitProject(home record.Home, slug, projectType, actor string) (devops.ConnectResult, error) {
	if err := devops.ValidateSlug(slug); err != nil {
		return devops.ConnectResult{}, err
	}
	pType := cmp.Or(strings.TrimSpace(projectType), "web-app")
	if err := devops.ValidateProjectType(pType); err != nil {
		return devops.ConnectResult{}, err
	}
	if _, ok, err := home.FindProjectByName(slug); err == nil && ok {
		return devops.ConnectResult{}, fmt.Errorf("%w: project %q is already registered", devops.ErrProjectExists, slug)
	}
	if b.Client == nil {
		return devops.ConnectResult{}, errors.New("GITHUB_TOKEN is required to create a project repository")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	owner := strings.TrimSpace(b.GitHubOwner)
	if owner == "" {
		if st, err := b.Client.CheckAuth(ctx); err == nil && st.Login != "" {
			owner = st.Login
		}
	}
	created, err := b.Client.CreateRepo(ctx, owner, slug, true, false)
	if err != nil {
		return devops.ConnectResult{}, err
	}
	repoDir := record.ProjectDir(home.Dir, slug)
	cp := record.ConnectedProject{
		Name:          slug,
		RepoDir:       repoDir,
		Repository:    created.FullName,
		DefaultBranch: cmp.Or(created.DefaultBranch, project.DefaultMainBranch),
		StagingBranch: project.DefaultStagingBranch,
		ConnectedBy:   actor,
	}
	if err := home.RegisterProject(cp); err != nil {
		return devops.ConnectResult{}, err
	}
	if err := b.Dispatch(home, "p:"+slug, "", "init-project", slug, created.FullName, actor, map[string]string{
		"project_type": pType,
	}); err != nil {
		return devops.ConnectResult{}, err
	}
	return devops.ConnectResult{
		Slug:          slug,
		RepoDir:       repoDir,
		Repository:    created.FullName,
		DefaultBranch: cp.DefaultBranch,
		StagingBranch: cp.StagingBranch,
		Created:       true,
		ProjectType:   pType,
	}, nil
}

func (b *Backend) AgentAvailability() map[string]ui.HarnessAvailabilityExport {
	hasGem := b.hasGeminiKey()
	hasAnt := b.hasAnthropicKey()
	hasAgyOAuth := b.agyOAuthEnabled()
	agyConnected := hasGem || hasAgyOAuth
	return map[string]ui.HarnessAvailabilityExport{
		"agy": {
			Installed: true,
			Connected: agyConnected,
			Reason:    reasonIf(!agyConnected, "Set T12_AGY_OAUTH=1 on Vercel (with AGY_OAUTH_TOKEN_B64 in GitHub Actions secrets), or set GEMINI_API_KEY."),
		},
		"claude": {
			Installed: true,
			Connected: hasAnt,
			Reason:    reasonIf(!hasAnt, "Set ANTHROPIC_API_KEY in Vercel and GitHub Actions secrets."),
		},
		"omp": {
			Installed: true,
			Connected: hasAnt,
			Reason:    reasonIf(!hasAnt, "Set ANTHROPIC_API_KEY in Vercel and GitHub Actions secrets."),
		},
	}
}

func reasonIf(cond bool, msg string) string {
	if cond {
		return msg
	}
	return ""
}

func (b *Backend) SetupStatus(ctx context.Context) setup.StatusResponse {
	gh := setup.GitHubSetupStatus{Installed: true}
	if b.Client != nil {
		if st, err := b.Client.CheckAuth(ctx); err == nil {
			gh.Connected = st.Authenticated
			gh.Login = st.Login
			gh.Name = st.Name
			gh.Error = st.Error
			if st.Authenticated {
				if repos, rErr := b.Client.ListRepos(ctx, "", 100); rErr == nil {
					gh.RepoCount = len(repos)
					gh.RepoCountTrim = len(repos) >= 100
				}
			}
		} else {
			gh.Error = err.Error()
		}
	} else {
		gh.Error = "GITHUB_TOKEN is not configured"
	}
	avail := b.AgentAvailability()
	agyStatus := setup.AgySetupStatus{
		Installed: true,
		Connected: avail["agy"].Connected,
		Mode:      "none",
		Error:     avail["agy"].Reason,
	}
	switch {
	case b.hasGeminiKey():
		agyStatus.Mode = "api_key"
		agyStatus.APIKeySet = true
	case b.agyOAuthEnabled():
		agyStatus.Mode = "oauth"
		agyStatus.OAuthPresent = true
	}
	claudeMode := "none"
	if avail["claude"].Connected {
		claudeMode = "api_key"
	}
	askMode := strings.TrimSpace(b.AskMode)
	if askMode == "" {
		if b.useWorkerForAsk(nil) {
			askMode = "worker"
		} else {
			askMode = "direct"
		}
	}
	workflowRepo := cmp.Or(strings.TrimSpace(b.WorkflowRepo), strings.TrimSpace(b.StateRepo))
	owner := cmp.Or(strings.TrimSpace(b.GitHubOwner), gh.Login)
	workerReady := gh.Connected && strings.TrimSpace(b.StateRepo) != "" && workflowRepo != ""
	cloud := &setup.CloudSetupStatus{
		Enabled:      true,
		StateRepo:    strings.TrimSpace(b.StateRepo),
		StateBranch:  cmp.Or(strings.TrimSpace(b.StateBranch), "main"),
		WorkflowRepo: workflowRepo,
		WorkflowFile: b.workflowFile(),
		GitHubOwner:  owner,
		AskMode:      askMode,
		AgyOAuth:     b.agyOAuthEnabled(),
		WorkerReady:  workerReady,
	}
	return setup.StatusResponse{
		EnvFile:    "Vercel + GitHub Actions Environment",
		NeedsSetup: !gh.Connected || (!avail["agy"].Connected && !avail["claude"].Connected),
		Cloud:      cloud,
		GitHub:     gh,
		Agy:        agyStatus,
		Claude:     setup.ClaudeSetupStatus{ClaudeInstalled: true, OmpInstalled: true, Connected: avail["claude"].Connected, Mode: claudeMode, APIKeySet: avail["claude"].Connected, Error: avail["claude"].Reason},
		Omp:        setup.OmpSetupStatus{Installed: true, Connected: avail["omp"].Connected, Profile: "cloud", AuthPresent: avail["omp"].Connected, Error: avail["omp"].Reason},
	}
}

func (b *Backend) TestProvider(ctx context.Context, provider string) (setup.TestResult, error) {
	switch provider {
	case "github":
		if b.Client == nil {
			return setup.TestResult{Provider: "github", OK: false, Error: "GITHUB_TOKEN is not set in Vercel environment variables."}, nil
		}
		st, err := b.Client.CheckAuth(ctx)
		if err != nil {
			return setup.TestResult{Provider: "github", OK: false, Error: err.Error()}, nil
		}
		if !st.Authenticated {
			return setup.TestResult{Provider: "github", OK: false, Error: cmp.Or(st.Error, "GitHub token is not authenticated.")}, nil
		}
		if repo := strings.TrimSpace(b.StateRepo); repo != "" {
			if _, gerr := b.Client.GetRepo(ctx, repo); gerr != nil {
				return setup.TestResult{Provider: "github", OK: false, Error: fmt.Sprintf("Authenticated as @%s, but cannot access state repo %s: %v", st.Login, repo, gerr)}, nil
			}
			return setup.TestResult{Provider: "github", OK: true, Message: fmt.Sprintf("Connected as @%s with access to SSoT %s.", st.Login, repo)}, nil
		}
		return setup.TestResult{Provider: "github", OK: true, Message: fmt.Sprintf("Connected as @%s.", st.Login)}, nil
	case "agy":
		if b.hasGeminiKey() {
			return setup.TestResult{Provider: "agy", OK: true, Message: "GEMINI_API_KEY is configured for direct turns and worker lanes."}, nil
		}
		if b.agyOAuthEnabled() {
			wfRepo := cmp.Or(strings.TrimSpace(b.WorkflowRepo), strings.TrimSpace(b.StateRepo))
			if wfRepo != "" && b.Client != nil {
				if _, gerr := b.Client.GetRepo(ctx, wfRepo); gerr != nil {
					return setup.TestResult{Provider: "agy", OK: false, Error: fmt.Sprintf("Cannot verify workflow repo %s: %v", wfRepo, gerr)}, nil
				}
			}
			return setup.TestResult{Provider: "agy", OK: true, Message: "agy Google OAuth worker mode is active; runs execute on GitHub Actions with AGY_OAUTH_TOKEN_B64."}, nil
		}
		return setup.TestResult{Provider: "agy", OK: false, Error: "Set T12_AGY_OAUTH=1 on Vercel and upload AGY_OAUTH_TOKEN_B64 via ./scripts/cloud-setup.sh --agy-oauth."}, nil
	case "claude", "omp":
		if b.hasAnthropicKey() {
			return setup.TestResult{Provider: provider, OK: true, Message: "ANTHROPIC_API_KEY is configured."}, nil
		}
		return setup.TestResult{Provider: provider, OK: false, Error: "Set ANTHROPIC_API_KEY in Vercel and GitHub Actions secrets."}, nil
	default:
		return setup.TestResult{}, fmt.Errorf("%w: unknown provider %q", setup.ErrBadInput, provider)
	}
}

func (b *Backend) GetFileContent(ctx context.Context, repoSlug, path, ref string) ([]byte, bool, error) {
	if b.Client == nil {
		return nil, false, errors.New("GITHUB_TOKEN is not configured")
	}
	return b.Client.GetFileContent(ctx, repoSlug, path, ref)
}

func (b *Backend) RunConfirmState(home record.Home, reqID, acceptor, projectName, repoSlug string) error {
	return nil
}

func (b *Backend) RunApprove(home record.Home, reqID, lane, by, rule, sendBack string, byObserver bool) error {
	events, err := home.Events(reqID)
	if err != nil {
		return err
	}
	parked := map[string]string{}
	for _, e := range events {
		switch {
		case e.Type == orchestrator.EvParked:
			parked[e.Lane] = cmp.Or(e.Step, orchestrator.Policy)
		case e.Type == record.EvStepDone:
			if step, ok := parked[e.Lane]; ok && e.Step == step {
				delete(parked, e.Lane)
			}
		case e.Type == orchestrator.EvSendBack:
			if step, ok := parked[e.Lane]; ok && e.Detail["from"] == step {
				delete(parked, e.Lane)
			}
		}
	}
	step, ok := parked[lane]
	if !ok {
		return fmt.Errorf("lane %s of %s is not waiting for an approval", lane, reqID)
	}
	if sendBack != "" {
		detail := map[string]any{
			"from": step, "to": orchestrator.Analyze, "kind": "retry-token", "free": false,
			"hash": "approval-" + lane, "resume": fmt.Sprintf("%s sent the change back instead of approving it: %s", by, sendBack),
		}
		if byObserver {
			detail["by"] = "observer"
		}
		_, err := home.Append(reqID, record.Event{Lane: lane, Step: orchestrator.Analyze, Type: orchestrator.EvSendBack, Detail: detail})
		return err
	}
	var matches []struct{ rule, why, patch string }
	for _, e := range events {
		if e.Lane == lane && e.Type == "merge-policy-match" && e.Detail["would_wait"] != true {
			r, _ := e.Detail["rule"].(string)
			w, _ := e.Detail["why"].(string)
			p, _ := e.Detail["patch_id"].(string)
			if rule == "" || r == rule {
				matches = append(matches, struct{ rule, why, patch string }{r, w, p})
			}
		}
	}
	if len(matches) == 0 {
		return errors.New("no waiting rule matched")
	}
	for _, m := range matches {
		if _, err := home.Append(reqID, record.Event{Lane: lane, Type: "merge-policy-approval", Detail: map[string]any{
			"rule": m.rule, "patch_id": m.patch, "by": by, "why": m.why,
		}}); err != nil {
			return err
		}
	}
	return nil
}

func (b *Backend) RunReleaseHoldOrSignoff(home record.Home, reqID, verb, by, why, projectName, tree string) error {
	ledger := release.LedgerOf(home, projectName)
	now := float64(time.Now().UnixMicro()) / 1e6
	switch verb {
	case "signoff":
		return ledger.SignOff(release.SignOff{Request: reqID, Tree: tree, By: by, At: now})
	case "hold":
		return ledger.Hold(release.Hold{Request: reqID, By: by, Why: why, At: now})
	default:
		return fmt.Errorf("unsupported release state verb %q", verb)
	}
}

func (b *Backend) RunChange(home record.Home, reqID, decision, by, to, newID string) error {
	return home.LockRequest(record.LockContext, reqID, func() error {
		ds, err := home.Decisions(reqID)
		if err != nil {
			return err
		}
		var target *record.Decision
		for i := range ds {
			if ds[i].ID == decision {
				target = &ds[i]
				break
			}
		}
		if target == nil {
			return fmt.Errorf("decision %q not found on %s", decision, reqID)
		}
		if _, err := home.WriteDecision(record.Decision{
			ID:         decision + "-change",
			Request:    reqID,
			Kind:       "change",
			Question:   target.Question,
			Options:    target.Options,
			Choice:     to,
			Reason:     fmt.Sprintf("%s changed %s from %q to %q", by, decision, target.Choice, to),
			By:         "person:" + by,
			Changeable: true,
		}); err != nil {
			return err
		}
		if newID == "" {
			newID = record.NewRequestID(time.Now())
		}
		_, err = home.Append(reqID, record.Event{Type: record.EvDecision, Detail: map[string]any{
			"id": decision, "to": to, "by": by, "new_request": newID,
		}})
		return err
	})
}

var _ ui.CloudBackend = (*Backend)(nil)
