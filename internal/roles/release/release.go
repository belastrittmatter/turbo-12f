package release

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/deslop"
	"github.com/huyle-gradion/turbo-12f/internal/rollup"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type Input struct {
	Home    record.Home
	Request string
	Lane    string
	Repo    string
	Slug    string
	Staging string
	Main    string
	Body    string
	Adopted bool
}

type Result struct {
	URL  string
	Body record.Ref
}

func Open(in Input) (Result, error) {
	start := time.Now()
	body := in.Body
	if body == "" && in.Home.DB != nil && in.Request != "" {
		closes, err := ClosingIssues(in.Home, in.Request)
		if err != nil {
			return Result{}, err
		}
		if body, err = RenderPRBody(in.Home, in.Request, GateResult{States: map[string]string{}}, nil, "", "", closes); err != nil {
			return Result{}, err
		}
	}
	did := []string{"rendered the plain request report from the records"}
	notDone := []string{"release gate check, sign-off and Hold back (D26)"}
	if in.Home.DB != nil && in.Request != "" {
		brief, err := rollup.BriefOf(in.Home, in.Request)
		if err != nil {
			return Result{}, err
		}
		did = append(did, "included AI authorship disclosure, automated gates summary, and bounded human review focus")
		for _, w := range brief.Warnings {
			notDone = append(notDone, w)
		}
		for _, pe := range brief.ProposalErrors {
			notDone = append(notDone, "Guardrail proposal warning: "+pe)
		}
	}
	hits, err := deslop.CheckProse("release-pr-body.md", body)
	if err != nil {
		return Result{}, err
	}
	for _, h := range hits {
		notDone = append(notDone, fmt.Sprintf("PR body prose warning (%s, line %d): %s", h.Rule, h.Line, h.Detail))
	}
	ref, err := in.Home.Evidence(in.Request, in.Lane, "release", "release-pr-body.md", []byte(body))
	if err != nil {
		return Result{}, err
	}
	res := Result{Body: ref}
	if in.Slug == "" {
		notDone = append(notDone, "no GitHub repository configured: the PR body is stored as evidence only")
	} else {
		if err := ensureRemote(in); err != nil {
			return res, writeBlocked(in, start, did, err)
		}
		branches := []string{in.Main, in.Staging}
		pushedMsg := "pushed " + in.Main + " and " + in.Staging + " to " + in.Slug
		if in.Adopted {
			branches = []string{in.Staging}
			pushedMsg = "pushed " + in.Staging + " to " + in.Slug
		}
		for _, br := range branches {
			if out, errOut, err := ghrepo.OSGitRun(context.Background(), in.Repo, "push", "origin", "--", "refs/heads/"+br+":refs/heads/"+br); err != nil {
				return res, writeBlocked(in, start, did, fmt.Errorf("push %s: %v %s", br, err, strings.TrimSpace(out+"\n"+errOut)))
			}
		}
		did = append(did, pushedMsg)
		url, err := gh(in.Repo, "pr", "list", "--repo", in.Slug, "--base", in.Main, "--head", in.Staging, "--state", "open", "--json", "url", "-q", ".[0].url")
		if err != nil {
			return res, writeBlocked(in, start, did, fmt.Errorf("gh pr list: %v %s", err, url))
		}
		title := "Release: " + time.Now().UTC().Format("2006-01-02")
		if url == "" {
			out, err := gh(in.Repo, "pr", "create", "--repo", in.Slug, "--base", in.Main, "--head", in.Staging, "--title", title, "--body", body)
			if err != nil {
				return res, writeBlocked(in, start, did, fmt.Errorf("gh pr create: %v %s", err, out))
			}
			url = store.LastLine(out)
			did = append(did, "opened the release pull request")
		} else {
			if out, err := gh(in.Repo, "pr", "edit", url, "--body", body); err != nil {
				return res, writeBlocked(in, start, did, fmt.Errorf("gh pr edit: %v %s", err, out))
			}
			did = append(did, "updated the release pull request")
		}
		res.URL = url
		if _, err := in.Home.Append(in.Request, record.Event{Lane: in.Lane, Role: "release", Type: record.EvReleasePR, Detail: map[string]any{"url": url}}); err != nil {
			return res, err
		}
	}
	_, err = in.Home.WriteReport(record.RoleReport{
		Role: "devops", Request: in.Request, Lane: in.Lane, Step: "release", Verdict: record.Pass,
		Did: did, Done: []string{"release pull request " + cmp.Or(res.URL, "body ready")}, NotDone: notDone,
		Next: "a person merges the release pull request", Evidence: []record.Ref{ref},
		Started: start.UTC(), Ended: time.Now().UTC(), Cost: record.Cost{Seconds: time.Since(start).Seconds()},
	})
	return res, err
}

func writeBlocked(in Input, start time.Time, did []string, cause error) error {
	if _, werr := in.Home.WriteReport(record.RoleReport{
		Role: "devops", Request: in.Request, Lane: in.Lane, Step: "release", Verdict: record.Blocked,
		Did: did, Done: []string{}, NotDone: []string{"release pull request"}, Next: "fix the GitHub access and rerun",
		Findings: []record.Finding{{ID: "release-github", Severity: record.Blocking, Message: cause.Error()}},
		Started:  start.UTC(), Ended: time.Now().UTC(), Cost: record.Cost{Seconds: time.Since(start).Seconds()},
	}); werr != nil {
		return errors.Join(cause, fmt.Errorf("write blocked release report: %w", werr))
	}
	return cause
}

func ensureRemote(in Input) error {
	if out, err := gh(in.Repo, "repo", "view", in.Slug, "--json", "name"); err != nil {
		if in.Adopted {
			return fmt.Errorf("gh repo view %s: %v %s", in.Slug, err, out)
		}
		if out, err := gh(in.Repo, "repo", "create", in.Slug, "--private"); err != nil {
			return fmt.Errorf("gh repo create %s: %v %s", in.Slug, err, out)
		}
	}
	wantRef, err := ghrepo.ParseRepoRef(in.Slug)
	if err != nil {
		return err
	}
	url := wantRef.CloneURL()
	if cur, err := gitio.Run(in.Repo, "remote", "get-url", "origin"); err != nil {
		if out, err := gitio.Run(in.Repo, "remote", "add", "origin", url); err != nil {
			return fmt.Errorf("git remote add: %v %s", err, out)
		}
	} else if !ghrepo.SameOriginRepo(cur, wantRef) {
		return fmt.Errorf("origin is %s, expected %s", strings.TrimSpace(cur), url)
	}
	return nil
}

func gh(dir string, args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}
