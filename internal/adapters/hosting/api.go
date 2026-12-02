// Package hosting is the network side of internal/hosting: it puts a built web project on the internet through a
// provider's own API, Vercel (static files) and Cloudflare (a Worker with its static assets and D1 databases, deployed
// by wrangler). Only t12-adapter links it; the core reaches it through hosting.Adapter. It holds no state and reads
// no environment but T12_WRANGLER: a caller gives it the credential it may use. Tokens are sent only in an
// Authorization header and are never part of an error.
package hosting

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

	core "github.com/huyle-gradion/turbo-12f/internal/hosting"
)

type apiClient struct {
	provider string
	base     string
	token    string
	http     *http.Client
}

func (c apiClient) client() *http.Client {
	if c.http != nil {
		return c.http
	}
	return &http.Client{Timeout: 60 * time.Second}
}

// do sends one request and decodes a JSON answer into out (nil to ignore it). body, when not nil, is sent as JSON
// unless raw is set.
func (c apiClient) do(ctx context.Context, method, path string, header map[string]string, body any, raw []byte, out any) error {
	var rd io.Reader
	if raw != nil {
		rd = bytes.NewReader(raw)
	} else if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.base, "/")+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", "turbo-12f-hosting")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return fmt.Errorf("%s: %s %s: %w", c.provider, method, strings.SplitN(path, "?", 2)[0], scrubURLError(err))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("%s: reading the answer: %w", c.provider, err)
	}
	if resp.StatusCode/100 != 2 {
		return c.failure(resp.StatusCode, data)
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("%s: unreadable answer: %w", c.provider, err)
		}
	}
	return nil
}

// failure reads the error both providers answer with: Vercel {"error":{"code","message"}}, Cloudflare
// {"errors":[{"code","message"}]}.
func (c apiClient) failure(status int, data []byte) error {
	var v struct {
		Error struct {
			Code    string   `json:"code"`
			Message string   `json:"message"`
			Missing []string `json:"missing"`
		} `json:"error"`
		Errors []struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(data, &v)
	ae := &core.APIError{Provider: c.provider, Status: status, Code: v.Error.Code, Message: v.Error.Message, Missing: v.Error.Missing}
	if ae.Message == "" && len(v.Errors) > 0 {
		parts := make([]string, 0, len(v.Errors))
		for _, e := range v.Errors {
			parts = append(parts, e.Message)
		}
		ae.Message = strings.Join(parts, "; ")
	}
	if strings.TrimSpace(ae.Message) == "" {
		ae.Message = http.StatusText(status)
	}
	return ae
}

// scrubURLError keeps the URL (which may carry a team id) out of a transport error: net/http errors quote it.
func scrubURLError(err error) error {
	var ue interface{ Unwrap() error }
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		return ue.Unwrap()
	}
	return err
}
