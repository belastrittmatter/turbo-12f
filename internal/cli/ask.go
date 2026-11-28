package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/fbreport"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

func loadIssueSnapshot(path string, expected ghissue.Ref) (ghissue.Issue, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ghissue.Issue{}, fmt.Errorf("read --issue-file %s: %w", path, err)
	}
	var issue ghissue.Issue
	if err := json.Unmarshal(data, &issue); err != nil {
		return ghissue.Issue{}, fmt.Errorf("decode --issue-file %s: %w", path, err)
	}
	if issue.Ref == "" {
		issue.Ref = expected.String()
	}
	if issue.URL == "" {
		issue.URL = expected.HTMLURL()
	}
	if issue.Repo == "" {
		issue.Repo = expected.Slug()
	}
	if issue.Number == 0 {
		issue.Number = expected.Number
	}
	if issue.Ref != expected.String() {
		return ghissue.Issue{}, fmt.Errorf("--issue-file holds %s, expected %s", issue.Ref, expected.String())
	}
	return issue, nil
}

func loadIssuesSnapshotFile(path string) ([]ghissue.Issue, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read --issues-file %s: %w", path, err)
	}
	var issues []ghissue.Issue
	if err := json.Unmarshal(data, &issues); err != nil {
		return nil, fmt.Errorf("decode --issues-file %s: %w", path, err)
	}
	return issues, nil
}

func resolveCLIMaxIssues(homeDir, productDir, repoSlug string) int {
	if productDir != "" {
		if _, prefs, err := product.LoadRepo(productDir); err == nil && prefs.MaxIssueInputs() > 0 {
			return ghissue.MaxIssues(prefs.MaxIssueInputs())
		}
	}
	if repoSlug != "" && homeDir != "" {
		if cp, ok, err := (record.Home{Dir: homeDir}).FindProductByRepo(repoSlug); err == nil && ok {
			if _, prefs, perr := product.LoadRepo(cp.RepoDir); perr == nil && prefs.MaxIssueInputs() > 0 {
				return ghissue.MaxIssues(prefs.MaxIssueInputs())
			}
		}
	}
	return ghissue.MaxIssues(0)
}

func normalizeIssuesSnapshotFile(path, repoSlug string, maxAllowed int) ([]ghissue.Issue, error) {
	loaded, err := loadIssuesSnapshotFile(path)
	if err != nil {
		return nil, err
	}
	limit := maxAllowed
	if limit <= 0 {
		limit = max(len(loaded), ghissue.MaxIssuesCap)
	}
	return ghissue.NormalizeIssues(loaded, repoSlug, limit)
}

func matchStartIssuesSnapshots(path string, wantRefs []ghissue.Ref, repoSlug string, maxAllowed int) ([]ghissue.Issue, error) {
	fileLimit := maxAllowed
	if len(wantRefs) > 0 {
		fileLimit = 0
	}
	normalized, err := normalizeIssuesSnapshotFile(path, repoSlug, fileLimit)
	if err != nil {
		return nil, err
	}
	if len(wantRefs) == 0 {
		return normalized, nil
	}
	byRef := make(map[string]ghissue.Issue, len(normalized))
	for _, iss := range normalized {
		byRef[strings.ToLower(iss.Ref)] = iss
	}
	out := make([]ghissue.Issue, 0, len(wantRefs))
	for _, ref := range wantRefs {
		iss, ok := byRef[strings.ToLower(ref.String())]
		if !ok {
			return nil, fmt.Errorf("--issues-file %s does not include %s", path, ref.String())
		}
		out = append(out, iss)
	}
	return out, nil
}

func parseIssueRefsForUpdate(e env, raws []string, scopeRepo string, maxAllowed int) ([]ghissue.Ref, error) {
	refs, err := ghissue.ParseRefs(raws, scopeRepo, maxAllowed)
	if err != nil {
		if errors.Is(err, ghissue.ErrTooManyIssues) {
			return nil, err
		}
		fmt.Fprintf(e.stderr, "t12: %v\n", err)
		return nil, errUsage
	}
	return refs, nil
}

func applyRequestIssueUpdate(
	e env,
	h record.Home,
	req string,
	addRaws, removeRaws, setRaws []string,
	clearAll bool,
	issuesFile, note, by string,
) (rolecontext.Result, rolecontext.Conversation, error) {
	if clearAll && (len(addRaws) > 0 || len(setRaws) > 0) {
		fmt.Fprintln(e.stderr, "t12: --clear cannot be used with --add or --set")
		return rolecontext.Result{}, rolecontext.Conversation{}, errUsage
	}
	if len(setRaws) > 0 && (len(addRaws) > 0 || len(removeRaws) > 0) {
		fmt.Fprintln(e.stderr, "t12: --set cannot be combined with --add or --remove")
		return rolecontext.Result{}, rolecontext.Conversation{}, errUsage
	}

	conv, err := rolecontext.View(h, req)
	if err != nil {
		return rolecontext.Result{}, rolecontext.Conversation{}, err
	}
	if conv.Confirmed != "" {
		return rolecontext.Result{}, rolecontext.Conversation{}, fmt.Errorf("request %s is already confirmed; a change to it is a new request", req)
	}

	scopeRepo := conv.Repository
	maxN := conv.MaxIssues
	if maxN <= 0 {
		maxN = ghissue.MaxIssues(0)
	}

	preloaded := map[string]ghissue.Issue{}
	var fileIssues []ghissue.Issue
	if issuesFile != "" {
		fileCap := maxN
		if len(setRaws) > 0 || len(addRaws) > 0 || len(removeRaws) > 0 {
			fileCap = 0
		}
		fileIssues, err = normalizeIssuesSnapshotFile(issuesFile, scopeRepo, fileCap)
		if err != nil {
			return rolecontext.Result{}, rolecontext.Conversation{}, err
		}
		for _, iss := range fileIssues {
			preloaded[strings.ToLower(iss.Ref)] = iss
		}
	}

	existing := make(map[string]ghissue.Issue, len(conv.Issues))
	for _, att := range conv.Issues {
		existing[strings.ToLower(att.Ref)] = ghissue.Issue{
			Ref:    att.Ref,
			URL:    att.URL,
			Title:  att.Title,
			State:  att.State,
			Author: att.Author,
			Labels: slices.Clone(att.Labels),
		}
	}
	resolveIssues := func(refs []ghissue.Ref) ([]ghissue.Issue, error) {
		out := make([]ghissue.Issue, 0, len(refs))
		for _, ref := range refs {
			key := strings.ToLower(ref.String())
			if iss, ok := preloaded[key]; ok {
				out = append(out, iss)
				continue
			}
			if iss, ok := existing[key]; ok {
				out = append(out, iss)
				continue
			}
			iss, ferr := e.readIssue(ref.String())
			if ferr != nil {
				return nil, ferr
			}
			out = append(out, iss)
		}
		return out, nil
	}

	var nextIssues []ghissue.Issue
	switch {
	case clearAll:
		nextIssues = []ghissue.Issue{}
	case len(setRaws) > 0:
		refs, perr := parseIssueRefsForUpdate(e, setRaws, scopeRepo, maxN)
		if perr != nil {
			return rolecontext.Result{}, rolecontext.Conversation{}, perr
		}
		if nextIssues, err = resolveIssues(refs); err != nil {
			return rolecontext.Result{}, rolecontext.Conversation{}, err
		}
	case issuesFile != "" && len(addRaws) == 0 && len(removeRaws) == 0:
		nextIssues = fileIssues
	default:
		removeRefs, perr := parseIssueRefsForUpdate(e, removeRaws, scopeRepo, max(maxN, len(removeRaws)))
		if perr != nil {
			return rolecontext.Result{}, rolecontext.Conversation{}, perr
		}
		removeSet := make(map[string]bool, len(removeRefs))
		for _, r := range removeRefs {
			removeSet[strings.ToLower(r.String())] = true
		}
		var rawTargets []string
		for _, cur := range conv.Issues {
			ref, rerr := ghissue.ParseRefInRepo(cur.Ref, "")
			if rerr != nil {
				continue
			}
			if !removeSet[strings.ToLower(ref.String())] {
				rawTargets = append(rawTargets, ref.String())
			}
		}
		rawTargets = append(rawTargets, addRaws...)
		targetRefs, perr := parseIssueRefsForUpdate(e, rawTargets, scopeRepo, maxN)
		if perr != nil {
			return rolecontext.Result{}, rolecontext.Conversation{}, perr
		}
		if nextIssues, err = resolveIssues(targetRefs); err != nil {
			return rolecontext.Result{}, rolecontext.Conversation{}, err
		}
	}

	res, err := rolecontext.UpdateIssues(h, req, nextIssues, note, rolecontext.Options{
		Person:    by,
		Session:   e.AskSession,
		MaxIssues: maxN,
	})
	if err != nil {
		return rolecontext.Result{}, rolecontext.Conversation{}, err
	}
	updatedConv, _ := rolecontext.View(h, req)
	return res, updatedConv, nil
}

func cmdAsk(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "conversation to answer")
	answer := set.String("answer", "", "the person's answer")
	productDir := set.String("product-dir", "", "an existing product's repository: the conversation changes it")
	repoFlag := set.String("repo", "", "GitHub repository (owner/repo or URL) to clone/adopt and improve")
	repoBranch := set.String("repo-branch", "", "default branch of --repo when already resolved (t12 ui passes this)")
	productType := set.String("type", "", "the kind of product: web-blog (default), web-app or desktop")
	by := set.String("by", "", "who writes (recorded on the input; t12 ui passes the signed-in email)")
	id := set.String("id", "", "the new conversation's id (t12 ui picks it to show the conversation at once); empty is a fresh one")
	issueFile := set.String("issue-file", "", "JSON snapshot of a pre-fetched GitHub issue (t12 ui passes this)")
	issuesFile := set.String("issues-file", "", "JSON array snapshot of pre-fetched GitHub issues (t12 ui passes this)")
	source := set.String("source", "", "the work item ref the conversation comes from (owner/repo#N): recorded without fetching from GitHub, reported to FactoryBench")
	draft := set.Bool("draft", false, "open a local draft conversation without a repository yet")
	resume := set.Bool("resume", false, "with --conversation: run the pending turn again (after a pause in t12 ui)")
	asJSON := set.Bool("json", false, "print JSON output")
	var issues, addIssues, removeIssues, setIssues, images stringList
	set.Var(&issues, "issue", "GitHub issue to import (owner/repo#N or URL; repeatable)")
	set.Var(&addIssues, "add-issue", "with --conversation: add a GitHub issue ref to the conversation (repeatable)")
	set.Var(&removeIssues, "remove-issue", "with --conversation: remove a GitHub issue ref from the conversation (repeatable)")
	set.Var(&setIssues, "set-issues", "with --conversation: replace attached GitHub issues (repeatable)")
	set.Var(&images, "image", "image file to attach (PNG, JPEG, WebP, GIF; repeatable, up to 5)")
	if err := parse(set, args); err != nil {
		return err
	}
	failUsage := func(msg string) error {
		if *asJSON {
			writeJSONError(e, errors.New(msg))
		} else {
			fmt.Fprintln(e.stderr, "t12: "+msg)
		}
		return errUsage
	}
	failErr := func(err error) error {
		if *asJSON && err != nil {
			writeJSONError(e, err)
		}
		return err
	}
	if len(issues) > 0 && *source != "" {
		return failUsage("--issue and --source cannot be used together")
	}
	if *repoFlag != "" && *productDir != "" {
		return failUsage("--repo and --product-dir cannot be used together")
	}
	var repoRef ghrepo.RepoRef
	if *repoBranch != "" && *repoFlag == "" {
		return failUsage("--repo-branch requires --repo")
	}
	if *repoBranch != "" {
		if berr := ghrepo.ValidateBranchName(*repoBranch); berr != nil {
			return failUsage(berr.Error())
		}
	}
	if *repoFlag != "" {
		var rerr error
		repoRef, rerr = ghrepo.ParseRepoRef(*repoFlag)
		if rerr != nil {
			return failUsage(fmt.Sprintf("--repo must be owner/repo or https://github.com/owner/repo, got %q (%v)", *repoFlag, rerr))
		}
	}
	if *issueFile != "" && *issuesFile != "" {
		return failUsage("--issue-file and --issues-file cannot be used together")
	}
	hasIssueUpdate := len(addIssues) > 0 || len(removeIssues) > 0 || len(setIssues) > 0
	if hasIssueUpdate && (len(issues) > 0 || *source != "" || *repoFlag != "") {
		return failUsage("--add-issue, --remove-issue, and --set-issues only go with --conversation")
	}
	if hasIssueUpdate && *req == "" {
		return failUsage("--add-issue, --remove-issue, and --set-issues require --conversation")
	}

	refFlag := ""
	switch {
	case len(issues) > 0:
		refFlag = "--issue"
	case *source != "":
		refFlag = "--source"
	case *repoFlag != "":
		refFlag = "--repo"
	}
	if refFlag != "" && *req != "" {
		return failUsage(fmt.Sprintf("%s opens a new conversation; it does not go with --conversation", refFlag))
	}
	if *resume && (*req == "" || *answer != "" || len(images) > 0 || hasIssueUpdate || *issuesFile != "") {
		return failUsage("--resume goes with --conversation and without --answer, --image, or issue updates")
	}
	if (hasIssueUpdate || *issuesFile != "") && *req != "" && len(images) > 0 {
		return failUsage("--image cannot be combined with issue updates; attach images with --answer on a separate turn")
	}
	if item, ok := fbreport.WorkItem(*source); *source != "" && (!ok || item["issue"] == json.Number("0")) {
		return failUsage(fmt.Sprintf("--source must be owner/repo#N, got %q", *source))
	}

	var scopeRepo string
	if *repoFlag != "" {
		scopeRepo = repoRef.Slug()
	} else if *productDir != "" {
		if prod, _, perr := product.LoadRepo(*productDir); perr == nil {
			scopeRepo = prod.Repository
		}
	}

	homeDir, err := resolveHomeDir(*home)
	if err != nil {
		return failErr(err)
	}
	maxCap := resolveCLIMaxIssues(homeDir, *productDir, scopeRepo)

	parsedIssueRefs, ierr := ghissue.ParseRefs(issues, scopeRepo, maxCap)
	if errors.Is(ierr, ghissue.ErrTooManyIssues) {
		return failErr(ierr)
	}
	if ierr != nil {
		return failUsage(fmt.Sprintf("--issue must be owner/repo#N or https://github.com/owner/repo/issues/N (%v)", ierr))
	}
	if *issueFile != "" && len(parsedIssueRefs) != 1 {
		return failUsage("--issue-file requires a single --issue")
	}
	text := strings.TrimSpace(strings.Join(set.Args(), " "))
	if *req == "" && len(parsedIssueRefs) == 0 && *issuesFile == "" && text == "" && len(images) == 0 {
		return failUsage("say what you want or attach an image, e.g. t12 ask --home H --product-dir P \"I want a blog for my bakery\"")
	}
	if *req != "" && strings.TrimSpace(*answer) == "" && len(images) == 0 && !*resume && !hasIssueUpdate && *issuesFile == "" {
		return failUsage("--answer, --image, --resume, or issue updates is required with --conversation")
	}
	if *req == "" {
		if *productDir == "" && *repoFlag == "" && !*draft {
			return failUsage("a new conversation requires a repository-backed product: pass --product-dir DIR or --repo OWNER/REPO (create a local product repo with `t12 repo init --name SLUG` or connect one with `t12 repo connect --repo OWNER/REPO`)")
		}
		if *productDir != "" {
			git := e.Git
			if git == nil {
				git = gitio.Exec
			}
			if !git.IsRepo(*productDir) {
				return failErr(fmt.Errorf("%s is not a git repository; pass a repository-backed --product-dir or --repo", *productDir))
			}
		}
	}

	var newID string
	var issueInput *rolecontext.IssueInput
	var startIssues []ghissue.Issue
	sourceRef := *source
	refExists := func(dir string) error {
		if refFlag != "" && !strings.ContainsAny(newID, "/\\") && newID != ".." {
			if _, serr := os.Stat(record.Home{Dir: dir}.RequestDir(newID)); serr == nil {
				return failUsage(fmt.Sprintf("request %s exists; %s only opens a new request", newID, refFlag))
			}
		}
		return nil
	}
	if *req == "" {
		newID = *id
		if newID == "" {
			newID = record.NewRequestID(time.Now())
		}
		if err := refExists(homeDir); err != nil {
			return err
		}
	}
	if len(images) > 0 {
		if _, err := imginput.ValidateFiles(images); err != nil {
			return failErr(err)
		}
	}
	if *req == "" && (len(parsedIssueRefs) > 0 || *issuesFile != "") {
		switch {
		case *issuesFile != "":
			var serr error
			startIssues, serr = matchStartIssuesSnapshots(*issuesFile, parsedIssueRefs, scopeRepo, maxCap)
			if serr != nil {
				return failErr(serr)
			}
		case len(parsedIssueRefs) == 1:
			var fetched ghissue.Issue
			var ferr error
			if *issueFile != "" {
				fetched, ferr = loadIssueSnapshot(*issueFile, parsedIssueRefs[0])
			} else {
				fetched, ferr = e.readIssue(parsedIssueRefs[0].String())
			}
			if ferr != nil {
				return failErr(ferr)
			}
			snapshot, serr := fetched.SnapshotJSON()
			if serr != nil {
				return failErr(serr)
			}
			issueInput = &rolecontext.IssueInput{
				Ref: fetched.Ref, URL: fetched.URL, Title: fetched.Title, State: fetched.State,
				Author: fetched.Author, InputText: fetched.FormatInput(text), Snapshot: snapshot,
			}
			sourceRef = fetched.Ref
		default:
			for _, ref := range parsedIssueRefs {
				fetched, ferr := e.readIssue(ref.String())
				if ferr != nil {
					return failErr(ferr)
				}
				startIssues = append(startIssues, fetched)
			}
		}
	}

	h, err := openHome(*home)
	if err != nil {
		return failErr(err)
	}
	startProductDir := *productDir
	startRepository := ""
	if *req == "" && *repoFlag != "" {
		if *productType != "" && !slices.Contains(product.ProductTypes, *productType) {
			return failErr(fmt.Errorf("unknown product type %q (expected one of %s)", *productType, strings.Join(product.ProductTypes, ", ")))
		}
		resolvedRef, meta, defaultBranch, cerr := resolveRepoMeta(e, repoRef, *repoBranch)
		if cerr != nil {
			return failErr(cerr)
		}
		if err := refExists(h.Dir); err != nil {
			return err
		}
		if err := h.WithActivity(func() error {
			return rolecontext.Open(h, newID, text, rolecontext.Options{
				Repository: resolvedRef.Slug(), DefaultBranch: defaultBranch, ProductType: *productType,
				Person: *by, Source: sourceRef, Issue: issueInput, Issues: startIssues, MaxIssues: maxCap, Images: images,
			})
		}); err != nil {
			return failErr(err)
		}
		conn, cerr := connectRepoResolved(e, h, resolvedRef, meta, defaultBranch, "", *productType, *by)
		if cerr != nil {
			_ = h.WithActivity(func() error {
				_, aerr := h.Append(newID, record.Event{
					Role:   rolecontext.Role,
					Type:   record.EvRequestBlocked,
					Detail: map[string]any{"reason": cerr.Error()},
				})
				return aerr
			})
			return failErr(cerr)
		}
		startProductDir = conn.RepoDir
		startRepository = conn.Repository
	}
	unlock, err := h.AcquireActivity()
	if err != nil {
		return failErr(err)
	}
	defer unlock()
	var res rolecontext.Result
	var updatedConv rolecontext.Conversation
	switch {
	case *req == "":
		if *repoFlag == "" {
			if err := refExists(h.Dir); err != nil {
				return err
			}
		}
		res, err = rolecontext.Start(h, newID, text, rolecontext.Options{
			ProductDir: startProductDir, Repository: startRepository, ProductType: *productType,
			Person: *by, Source: sourceRef, Issue: issueInput, Issues: startIssues, MaxIssues: maxCap,
			Images: images, Session: e.AskSession,
		})
	case hasIssueUpdate || *issuesFile != "":
		res, updatedConv, err = applyRequestIssueUpdate(e, h, *req, addIssues, removeIssues, setIssues, false, *issuesFile, *answer, *by)
	default:
		res, err = rolecontext.Answer(h, *req, *answer, rolecontext.Options{Person: *by, Images: images, Session: e.AskSession})
	}
	if err != nil {
		return failErr(err)
	}
	if *asJSON {
		return writeAskJSON(e, h, res, updatedConv, (hasIssueUpdate || *issuesFile != "") && *req != "")
	}
	fmt.Fprintf(e.stdout, "conversation: %s (turn %d)\n\n%s\n", res.Request, res.Turn, strings.TrimSpace(res.Message))
	if res.PlainPath != "" {
		fmt.Fprintf(e.stdout, "\nplain view: %s\nsrs: %s\n", res.PlainPath, res.SRSPath)
	}
	if res.Ready {
		fmt.Fprintf(e.stdout, "\nready: confirm with `t12 confirm --home %s --conversation %s --acceptor NAME --product-dir DIR --name SLUG`\n", h.Dir, res.Request)
	} else {
		fmt.Fprintf(e.stdout, "\n%s\nanswer with `t12 ask --home %s --conversation %s --answer \"...\"`\n", res.Waiting, h.Dir, res.Request)
	}
	return nil
}

func writeAskJSON(e env, h record.Home, res rolecontext.Result, view rolecontext.Conversation, includeEmptyIssues bool) error {
	out := map[string]any{
		"request":    res.Request,
		"turn":       res.Turn,
		"ready":      res.Ready,
		"waiting":    res.Waiting,
		"message":    strings.TrimSpace(res.Message),
		"questions":  res.Questions,
		"missing":    res.Missing,
		"refused":    res.Refused,
		"change_id":  res.ChangeID,
		"draft_dir":  res.DraftDir,
		"plain_path": res.PlainPath,
		"srs_path":   res.SRSPath,
		"decisions":  res.Decisions,
	}
	var verr error
	if view.Messages == nil && view.Product == "" && len(view.Issues) == 0 {
		view, verr = rolecontext.View(h, res.Request)
	}
	if verr == nil {
		for k, v := range map[string]string{
			"product":        view.Product,
			"product_dir":    view.ProductDir,
			"repository":     view.Repository,
			"default_branch": view.DefaultBranch,
			"staging_branch": view.StagingBranch,
		} {
			if v != "" {
				out[k] = v
			}
		}
		if len(view.Issues) > 0 {
			out["issues"] = view.Issues
		} else if includeEmptyIssues {
			out["issues"] = []rolecontext.AttachedIssue{}
		}
		if view.MaxIssues > 0 {
			out["max_issues"] = view.MaxIssues
		}
	}
	if sum, serr := rolecontext.HomeSummary(h, res.Request); serr == nil && sum.DraftTitle != "" {
		out["draft_title"] = sum.DraftTitle
	}
	return writeJSON(e, out)
}
