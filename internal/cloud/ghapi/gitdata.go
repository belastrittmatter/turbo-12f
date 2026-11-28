package ghapi

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
)

type CompareFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"`
	SHA              string `json:"sha"`
}

type CompareResult struct {
	Status       string        `json:"status"`
	AheadBy      int           `json:"ahead_by"`
	TotalCommits int           `json:"total_commits"`
	Files        []CompareFile `json:"files"`
}

type TreeEntry struct {
	Path string  `json:"path"`
	Mode string  `json:"mode"`
	Type string  `json:"type"`
	SHA  *string `json:"sha"`
}

func (c *Client) GetRef(ctx context.Context, repoSlug, branch string) (sha string, exists bool, err error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return "", false, err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/ref/heads/%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), escapeFilePath(branch))
	var out struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		var gerr *ghcli.Error
		if errors.As(err, &gerr) && (gerr.Kind == ghcli.KindNotFound || errors.Is(err, ErrConflict)) {
			return "", false, nil
		}
		return "", false, err
	}
	return out.Object.SHA, out.Object.SHA != "", nil
}

func (c *Client) GetCommitTree(ctx context.Context, repoSlug, commitSHA string) (string, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/commits/%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.PathEscape(commitSHA))
	var out struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return "", err
	}
	return out.Tree.SHA, nil
}

func (c *Client) DownloadTarball(ctx context.Context, repoSlug, ref string) ([]byte, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repos/%s/%s/tarball/%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), escapeFilePath(ref))
	return c.doRaw(ctx, http.MethodGet, path)
}

func (c *Client) CompareCommits(ctx context.Context, repoSlug, baseSHA, headSHA string) (CompareResult, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return CompareResult{}, err
	}
	path := fmt.Sprintf("/repos/%s/%s/compare/%s...%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.PathEscape(baseSHA), url.PathEscape(headSHA))
	var out CompareResult
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return CompareResult{}, err
	}
	return out, nil
}

func (c *Client) GetBlob(ctx context.Context, repoSlug, sha string) ([]byte, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return nil, err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/blobs/%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), url.PathEscape(sha))
	var out struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	if out.Encoding != "" && out.Encoding != "base64" {
		return nil, fmt.Errorf("unsupported blob encoding %q", out.Encoding)
	}
	clean := strings.ReplaceAll(strings.ReplaceAll(out.Content, "\n", ""), "\r", "")
	return base64.StdEncoding.DecodeString(clean)
}

func (c *Client) CreateBlob(ctx context.Context, repoSlug string, data []byte) (string, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/blobs", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	var out struct {
		SHA string `json:"sha"`
	}
	err = c.do(ctx, http.MethodPost, path, map[string]any{
		"content":  base64.StdEncoding.EncodeToString(data),
		"encoding": "base64",
	}, &out)
	return out.SHA, err
}

func (c *Client) CreateTree(ctx context.Context, repoSlug, baseTreeSHA string, entries []TreeEntry) (string, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/trees", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	payload := map[string]any{"tree": entries}
	if baseTreeSHA != "" {
		payload["base_tree"] = baseTreeSHA
	}
	var out struct {
		SHA string `json:"sha"`
	}
	err = c.do(ctx, http.MethodPost, path, payload, &out)
	return out.SHA, err
}

func (c *Client) CreateCommit(ctx context.Context, repoSlug, message, treeSHA string, parents []string) (string, error) {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return "", err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/commits", url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name))
	var out struct {
		SHA string `json:"sha"`
	}
	err = c.do(ctx, http.MethodPost, path, map[string]any{
		"message": message,
		"tree":    treeSHA,
		"parents": parents,
	}, &out)
	return out.SHA, err
}

func (c *Client) UpdateRef(ctx context.Context, repoSlug, branch, sha string, force bool) error {
	parsed, err := ghrepo.ParseRepoRef(repoSlug)
	if err != nil {
		return err
	}
	path := fmt.Sprintf("/repos/%s/%s/git/refs/heads/%s",
		url.PathEscape(parsed.Owner), url.PathEscape(parsed.Name), escapeFilePath(branch))
	return c.do(ctx, http.MethodPatch, path, map[string]any{
		"sha":   sha,
		"force": force,
	}, nil)
}
