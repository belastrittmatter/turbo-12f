package backend

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/ghapi"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
	"github.com/huyle-gradion/turbo-12f/internal/ui"
)

func (b *Backend) SyncProjectPlan(ctx context.Context, home record.Home, reqID, productName, repoSlug, actor string) (string, []ui.GitHubManagedIssueExport, error) {
	return SyncPlanIssues(ctx, b.Client, home, reqID, productName, repoSlug, b.GitHubOwner, actor)
}

func (b *Backend) CreateProjectIssue(ctx context.Context, home record.Home, reqID, repoSlug, title, body, actor string) (ui.GitHubManagedIssueExport, error) {
	if b.Client == nil {
		return ui.GitHubManagedIssueExport{}, errors.New("GITHUB_TOKEN is required to create GitHub issues")
	}
	created, err := b.Client.CreateIssue(ctx, repoSlug, title, body, nil)
	if err != nil {
		return ui.GitHubManagedIssueExport{}, err
	}
	out := ui.GitHubManagedIssueExport{
		Number: created.Number,
		Ref:    created.Ref,
		Title:  created.Title,
		URL:    created.URL,
		State:  cmp.Or(created.State, "open"),
		Kind:   "custom",
	}
	_, err = home.Append(reqID, record.Event{
		Type: "github-issue-synced",
		Detail: map[string]any{
			"kind":   "custom",
			"repo":   repoSlug,
			"number": created.Number,
			"ref":    created.Ref,
			"title":  created.Title,
			"url":    created.URL,
			"state":  out.State,
			"by":     actor,
		},
	})
	return out, err
}

func SyncPlanIssues(ctx context.Context, client *ghapi.Client, home record.Home, reqID, productName, repoSlug, owner, actor string) (string, []ui.GitHubManagedIssueExport, error) {
	if client == nil {
		return repoSlug, nil, errors.New("GITHUB_TOKEN is required to sync plan and issues to GitHub")
	}
	events, err := home.Events(reqID)
	if err != nil {
		return repoSlug, nil, err
	}

	var out []ui.GitHubManagedIssueExport
	hasPlan := false
	planNumber := 0
	syncedTitles := map[string]bool{}
	var approvedTokens map[string]string

	for _, ev := range events {
		switch ev.Type {
		case "github-repo-linked":
			if repoSlug == "" {
				if r, _ := ev.Detail["repo"].(string); strings.TrimSpace(r) != "" {
					repoSlug = strings.TrimSpace(r)
				}
			}
		case "mock-ui-approved":
			if rawTok, ok := ev.Detail["tokens"].(map[string]any); ok && len(rawTok) > 0 {
				approvedTokens = make(map[string]string, len(rawTok))
				for k, v := range rawTok {
					if vs, ok := v.(string); ok {
						approvedTokens[k] = vs
					}
				}
			}
		case "github-issue-synced":
			kind, _ := ev.Detail["kind"].(string)
			title, _ := ev.Detail["title"].(string)
			ref, _ := ev.Detail["ref"].(string)
			u, _ := ev.Detail["url"].(string)
			state, _ := ev.Detail["state"].(string)
			numFloat, _ := ev.Detail["number"].(float64)
			num := int(numFloat)
			if kind == "plan" {
				hasPlan = true
				planNumber = num
			}
			if title != "" {
				syncedTitles[title] = true
			}
			if capName, _ := ev.Detail["capability"].(string); capName != "" {
				syncedTitles["cap:"+capName] = true
			}
			out = append(out, ui.GitHubManagedIssueExport{
				Number: num,
				Ref:    ref,
				Title:  title,
				URL:    u,
				State:  cmp.Or(state, "open"),
				Kind:   kind,
			})
		}
	}

	c, _ := rolecontext.View(home, reqID)
	if repoSlug == "" {
		repoSlug = c.Repository
	}
	if repoSlug == "" && productName != "" {
		if cp, ok, perr := home.FindProductByName(productName); perr == nil && ok {
			repoSlug = cp.Repository
		}
	}
	if repoSlug == "" && productName != "" {
		resolvedOwner := strings.TrimSpace(owner)
		if resolvedOwner == "" {
			if st, aerr := client.CheckAuth(ctx); aerr == nil && st.Login != "" {
				resolvedOwner = st.Login
			}
		}
		if resolvedOwner != "" {
			candidate := resolvedOwner + "/" + productName
			meta, gerr := client.GetRepo(ctx, candidate)
			if gerr != nil {
				var ge *ghcli.Error
				if errors.As(gerr, &ge) && ge.Kind == ghcli.KindNotFound {
					meta, gerr = client.CreateRepo(ctx, resolvedOwner, productName, true, false)
				}
			}
			if gerr != nil {
				return "", out, gerr
			}
			repoSlug = cmp.Or(meta.FullName, candidate)
			defaultBranch := cmp.Or(meta.DefaultBranch, product.DefaultMainBranch)
			_, _ = home.Append(reqID, record.Event{
				Type: "github-repo-linked",
				Detail: map[string]any{
					"repo": repoSlug,
					"url":  cmp.Or(meta.HTMLURL, "https://github.com/"+repoSlug),
					"by":   actor,
				},
			})
			if _, ok, _ := home.FindProductByName(productName); !ok {
				_ = home.RegisterProduct(record.ConnectedProduct{
					Name:          productName,
					RepoDir:       record.ProductDir(home.Dir, productName),
					Repository:    repoSlug,
					DefaultBranch: defaultBranch,
					StagingBranch: product.DefaultStagingBranch,
					ConnectedBy:   actor,
				})
			}
		}
	}
	if repoSlug == "" {
		return "", out, nil
	}

	plainBody := ""
	if c.PlainPath != "" {
		if raw, rerr := os.ReadFile(c.PlainPath); rerr == nil {
			plainBody = strings.TrimSpace(string(raw))
		}
	}

	if !hasPlan {
		planTitle := "[Plan] " + cmp.Or(draftTitle(c.Draft), productName, reqID)
		if !syncedTitles[planTitle] {
			var b strings.Builder
			b.WriteString(cmp.Or(plainBody, draftSummary(c)))
			if len(approvedTokens) > 0 {
				b.WriteString("\n\n### Approved Design Tokens\n")
				for k, v := range approvedTokens {
					fmt.Fprintf(&b, "- **%s**: `%s`\n", k, v)
				}
			}
			fmt.Fprintf(&b, "\n\n---\nSynced from turbo-12f conversation `%s`.\n", reqID)
			created, cerr := client.CreateIssue(ctx, repoSlug, planTitle, b.String(), []string{"plan"})
			if cerr != nil {
				return repoSlug, out, cerr
			}
			planNumber = created.Number
			item := ui.GitHubManagedIssueExport{
				Number: created.Number,
				Ref:    created.Ref,
				Title:  created.Title,
				URL:    created.URL,
				State:  cmp.Or(created.State, "open"),
				Kind:   "plan",
			}
			out = append(out, item)
			syncedTitles[planTitle] = true
			_, _ = home.Append(reqID, record.Event{
				Type: "github-issue-synced",
				Detail: map[string]any{
					"kind":   "plan",
					"repo":   repoSlug,
					"number": created.Number,
					"ref":    created.Ref,
					"title":  created.Title,
					"url":    created.URL,
					"state":  item.State,
					"by":     actor,
				},
			})
		}
	}

	if c.Draft != nil {
		for _, cp := range c.Draft.Capabilities {
			if cp.Name == "" || cp.Name == spec.QualityCapability {
				continue
			}
			if syncedTitles["cap:"+cp.Name] {
				continue
			}
			featTitle := "[Feature] " + strings.ReplaceAll(cp.Name, "-", " ")
			if syncedTitles[featTitle] {
				continue
			}
			var fb strings.Builder
			if cp.Story != "" {
				fb.WriteString(cp.Story)
				fb.WriteString("\n\n")
			}
			if len(cp.Requirements) > 0 {
				fb.WriteString("### Acceptance Criteria\n")
				for _, rq := range cp.Requirements {
					fmt.Fprintf(&fb, "- [ ] **%s**: %s\n", rq.Title, rq.Text)
					for _, sc := range rq.Scenarios {
						fmt.Fprintf(&fb, "  - [ ] Scenario: %s\n", sc.Name)
					}
				}
			}
			if planNumber > 0 {
				fmt.Fprintf(&fb, "\nPart of #%d\n", planNumber)
			}
			created, cerr := client.CreateIssueWithOptions(ctx, repoSlug, ghapi.IssueCreateOptions{
				Title:  featTitle,
				Body:   fb.String(),
				Labels: []string{cp.TaskType(), kanban.StatusBacklog},
			})
			if cerr != nil {
				return repoSlug, out, cerr
			}
			item := ui.GitHubManagedIssueExport{
				Number: created.Number,
				Ref:    created.Ref,
				Title:  created.Title,
				URL:    created.URL,
				State:  cmp.Or(created.State, "open"),
				Kind:   "feature",
			}
			out = append(out, item)
			syncedTitles["cap:"+cp.Name] = true
			syncedTitles[featTitle] = true
			_, _ = home.Append(reqID, record.Event{
				Type: "github-issue-synced",
				Detail: map[string]any{
					"kind":       "feature",
					"capability": cp.Name,
					"repo":       repoSlug,
					"number":     created.Number,
					"ref":        created.Ref,
					"title":      created.Title,
					"url":        created.URL,
					"state":      item.State,
					"by":         actor,
				},
			})
		}
	}
	return repoSlug, out, nil
}

func draftTitle(d *spec.Change) string {
	if d == nil {
		return ""
	}
	return strings.TrimSpace(d.Title)
}

func draftSummary(c rolecontext.Conversation) string {
	var b strings.Builder
	if c.Draft != nil && c.Draft.Why != "" {
		b.WriteString(c.Draft.Why)
		b.WriteString("\n\n")
	}
	for _, k := range spec.MustHaveKeys {
		mh := c.MustHaves.Get(k)
		if mh.Given() {
			fmt.Fprintf(&b, "- **%s**: %s\n", spec.MustHaveLabels[k], mh.Text)
		}
	}
	return strings.TrimSpace(b.String())
}
