package ghapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghcli"
)

const defaultBaseURL = "https://api.github.com"

var ErrConflict = errors.New("github git ref conflict")

type Client struct {
	Token   string
	BaseURL string
	HTTP    *http.Client
}

type apiErrorBody struct {
	Message string `json:"message"`
}

func (c *Client) baseURL() string {
	b := strings.TrimSpace(c.BaseURL)
	if b == "" {
		return defaultBaseURL
	}
	return strings.TrimRight(b, "/")
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func (c *Client) newRequest(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	url := c.baseURL() + "/" + strings.TrimLeft(path, "/")
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "turbo-12f-cloud")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if strings.TrimSpace(c.Token) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Token))
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var bodyReader io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := c.newRequest(ctx, method, path, bodyReader)
	if err != nil {
		return err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return &ghcli.Error{Kind: ghcli.KindUnavailable, Msg: err.Error(), Err: err}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return &ghcli.Error{Kind: ghcli.KindUnavailable, Msg: err.Error(), Err: err}
	}
	if resp.StatusCode >= 400 {
		return decodeError(resp.StatusCode, resp.Header, raw)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) doRaw(ctx context.Context, method, path string) ([]byte, error) {
	req, err := c.newRequest(ctx, method, path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, &ghcli.Error{Kind: ghcli.KindUnavailable, Msg: err.Error(), Err: err}
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, &ghcli.Error{Kind: ghcli.KindUnavailable, Msg: err.Error(), Err: err}
	}
	if resp.StatusCode >= 400 {
		return nil, decodeError(resp.StatusCode, resp.Header, raw)
	}
	return raw, nil
}

func decodeError(status int, header http.Header, raw []byte) error {
	var body apiErrorBody
	_ = json.Unmarshal(raw, &body)
	msg := strings.TrimSpace(body.Message)
	if msg == "" {
		msg = fmt.Sprintf("github api HTTP %d", status)
	}
	switch status {
	case http.StatusUnauthorized:
		return &ghcli.Error{Kind: ghcli.KindAuth, Msg: msg}
	case http.StatusForbidden:
		if header.Get("X-RateLimit-Remaining") == "0" || strings.Contains(strings.ToLower(msg), "rate limit") {
			return &ghcli.Error{Kind: ghcli.KindRateLimit, Msg: msg}
		}
		// GitHub names the App permissions the endpoint accepts; without them "Resource not accessible by
		// integration" leaves the person guessing which setting to change.
		if need := strings.TrimSpace(header.Get("X-Accepted-GitHub-Permissions")); need != "" {
			msg += " (the GitHub App needs: " + need + ")"
		}
		return &ghcli.Error{Kind: ghcli.KindForbidden, Msg: msg}
	case http.StatusTooManyRequests:
		return &ghcli.Error{Kind: ghcli.KindRateLimit, Msg: msg}
	case http.StatusNotFound:
		return &ghcli.Error{Kind: ghcli.KindNotFound, Msg: msg}
	case http.StatusConflict, http.StatusUnprocessableEntity:
		return fmt.Errorf("%w: %w", ErrConflict, &ghcli.Error{Kind: ghcli.KindInvalid, Msg: msg})
	case http.StatusBadRequest:
		return &ghcli.Error{Kind: ghcli.KindInvalid, Msg: msg}
	default:
		if status >= 500 {
			return &ghcli.Error{Kind: ghcli.KindUnavailable, Msg: msg}
		}
		return &ghcli.Error{Kind: ghcli.KindInvalid, Msg: msg}
	}
}
