package hosting

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	core "github.com/huyle-gradion/turbo-12f/internal/hosting"
)

// VercelBase is Vercel's REST API.
const VercelBase = "https://api.vercel.com"

// Vercel deploys static files to a Vercel account or team. Vercel serves static output only: an app that needs its
// Worker cannot use it (see core.Project.NeedsServer).
type Vercel struct {
	Token string
	// Team is a team slug or id (team_...), "" for the token's personal account.
	Team string
	// BaseURL is the API's address; "" is Vercel's own. A test points it at a fake.
	BaseURL string
	HTTP    *http.Client
	// PollEvery and PollFor bound the wait for a deployment to become ready (defaults 2s and 3 minutes).
	PollEvery, PollFor time.Duration
	Sleep              func(time.Duration)
}

func (v Vercel) api() apiClient {
	base := v.BaseURL
	if base == "" {
		base = VercelBase
	}
	return apiClient{provider: "Vercel", base: base, token: v.Token, http: v.HTTP}
}

// scope is the query the team goes in.
func (v Vercel) scope(extra url.Values) string {
	q := url.Values{}
	for k, vals := range extra {
		q[k] = vals
	}
	if t := strings.TrimSpace(v.Team); t != "" {
		if strings.HasPrefix(t, "team_") {
			q.Set("teamId", t)
		} else {
			q.Set("slug", t)
		}
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

type vercelFile struct {
	File string `json:"file"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
	path string
}

// vercelFiles lists the files of dir with their digests. A project that does not carry its own vercel.json gets
// one that serves index.html for any path that is not a file (a single-page app's routes).
func vercelFiles(dir string) ([]vercelFile, error) {
	var out []vercelFile
	hasConfig := false
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file", p)
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if rel == "vercel.json" {
			hasConfig = true
		}
		out = append(out, vercelFile{File: rel, SHA: sha1Hex(data), Size: int64(len(data)), path: p})
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s holds no files to deploy", dir)
	}
	if !hasConfig {
		data := []byte(spaConfig)
		out = append(out, vercelFile{File: "vercel.json", SHA: sha1Hex(data), Size: int64(len(data)), path: ""})
	}
	return out, nil
}

const spaConfig = `{"rewrites":[{"source":"/(.*)","destination":"/index.html"}]}`

func sha1Hex(b []byte) string {
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

// Deploy uploads the files and waits for the deployment to be ready.
func (v Vercel) Deploy(ctx context.Context, d core.VercelDeploy) (core.VercelResult, error) {
	name := core.ProjectName(d.Project)
	if name == "" {
		return core.VercelResult{}, fmt.Errorf("Vercel: %q is not a usable project name", d.Project)
	}
	files, err := vercelFiles(d.Dir)
	if err != nil {
		return core.VercelResult{}, err
	}
	body := map[string]any{
		"name":            name,
		"files":           files,
		"projectSettings": map[string]any{"framework": nil},
	}
	if d.Production {
		body["target"] = "production"
	}
	var created struct {
		ID    string   `json:"id"`
		URL   string   `json:"url"`
		Alias []string `json:"alias"`
		State string   `json:"readyState"`
	}
	query := v.scope(url.Values{"skipAutoDetectionConfirmation": {"1"}})
	api := v.api()
	// Files the project has never seen are refused with the list that is missing: upload those, ask again.
	for attempt := 0; ; attempt++ {
		err = api.do(ctx, http.MethodPost, "/v13/deployments"+query, nil, body, nil, &created)
		var ae *core.APIError
		if err == nil {
			break
		}
		if !asAPIError(err, &ae) || ae.Code != "missing_files" || attempt >= 1 {
			return core.VercelResult{}, err
		}
		if err := v.upload(ctx, files, ae.Missing); err != nil {
			return core.VercelResult{}, err
		}
	}
	res := core.VercelResult{ID: created.ID, Project: name, URL: "https://" + created.URL}
	if created.State != "READY" {
		alias, err := v.waitReady(ctx, created.ID)
		if err != nil {
			return res, err
		}
		created.Alias = alias
	}
	if d.Production {
		for _, a := range created.Alias {
			if strings.HasSuffix(a, ".vercel.app") {
				res.URL = "https://" + a
				break
			}
		}
	}
	var notes []string
	if d.Public {
		if err := api.do(ctx, http.MethodPatch, "/v9/projects/"+url.PathEscape(name)+v.scope(nil), nil,
			map[string]any{"ssoProtection": nil}, nil, nil); err != nil {
			notes = append(notes, "could not turn Vercel Authentication off, so the site may ask visitors to sign in: "+err.Error())
		}
	}
	if d.Domain != "" {
		if err := api.do(ctx, http.MethodPost, "/v10/projects/"+url.PathEscape(name)+"/domains"+v.scope(nil), nil,
			map[string]any{"name": d.Domain}, nil, nil); err != nil {
			notes = append(notes, "could not attach "+d.Domain+", the Vercel address is used: "+err.Error())
		} else {
			res.URL = "https://" + d.Domain
		}
	}
	res.Note = strings.Join(notes, "; ")
	return res, nil
}

func (v Vercel) upload(ctx context.Context, files []vercelFile, missing []string) error {
	want := map[string]bool{}
	for _, m := range missing {
		want[m] = true
	}
	sent := map[string]bool{}
	for _, f := range files {
		if !want[f.SHA] || sent[f.SHA] {
			continue
		}
		sent[f.SHA] = true
		var data []byte
		if f.path == "" {
			data = []byte(spaConfig)
		} else {
			var err error
			if data, err = os.ReadFile(f.path); err != nil {
				return err
			}
		}
		if err := v.api().do(ctx, http.MethodPost, "/v2/files"+v.scope(nil), map[string]string{"x-vercel-digest": f.SHA}, nil, data, nil); err != nil {
			return err
		}
	}
	return nil
}

func asAPIError(err error, target **core.APIError) bool {
	ae, ok := err.(*core.APIError)
	if ok {
		*target = ae
	}
	return ok
}

func (v Vercel) waitReady(ctx context.Context, id string) ([]string, error) {
	every, limit, sleep := v.PollEvery, v.PollFor, v.Sleep
	if every <= 0 {
		every = 2 * time.Second
	}
	if limit <= 0 {
		limit = 3 * time.Minute
	}
	if sleep == nil {
		sleep = time.Sleep
	}
	for waited := time.Duration(0); ; waited += every {
		var d struct {
			State string   `json:"readyState"`
			Alias []string `json:"alias"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := v.api().do(ctx, http.MethodGet, "/v13/deployments/"+url.PathEscape(id)+v.scope(nil), nil, nil, nil, &d); err != nil {
			return nil, err
		}
		switch d.State {
		case "READY":
			return d.Alias, nil
		case "ERROR", "CANCELED":
			return nil, fmt.Errorf("Vercel: the deployment ended as %s: %s", d.State, d.Error.Message)
		}
		if waited >= limit {
			return nil, fmt.Errorf("Vercel: the deployment was still %s after %s", d.State, limit)
		}
		sleep(every)
	}
}

// DeleteProject removes a project with all its deployments and domains. A project that is gone is not an error.
func (v Vercel) DeleteProject(ctx context.Context, name string) error {
	err := v.api().do(ctx, http.MethodDelete, "/v9/projects/"+url.PathEscape(core.ProjectName(name))+v.scope(nil), nil, nil, nil, nil)
	if err != nil && !core.IsNotFound(err) {
		return err
	}
	return nil
}

// Verify asks Vercel who the token is, which costs nothing and changes nothing. It checks the team too.
func (v Vercel) Verify(ctx context.Context) error {
	if strings.TrimSpace(v.Team) != "" {
		return v.api().do(ctx, http.MethodGet, "/v2/teams"+v.teamPath(), nil, nil, nil, nil)
	}
	return v.api().do(ctx, http.MethodGet, "/v2/user", nil, nil, nil, nil)
}

func (v Vercel) teamPath() string {
	t := strings.TrimSpace(v.Team)
	if strings.HasPrefix(t, "team_") {
		return "/" + url.PathEscape(t)
	}
	return "?slug=" + url.QueryEscape(t)
}
