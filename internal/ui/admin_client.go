package ui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

func adminHTTPClient(sockPath string) *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", sockPath)
			},
		},
	}
}

func adminDo(ctx context.Context, sockPath, method, path string, maxBytes int64) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, "http://unix"+path, nil)
	if err != nil {
		return 0, nil, err
	}
	resp, err := adminHTTPClient(sockPath).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, body, nil
}

type adminHTTPError struct {
	op   string
	code int
	body string
}

func (e *adminHTTPError) Error() string {
	return fmt.Sprintf("admin %s HTTP %d: %s", e.op, e.code, e.body)
}

func FetchAdminStatus(ctx context.Context, sockPath string, waitPreview bool) (AdminStatus, error) {
	path := "/status"
	if waitPreview {
		path += "?wait_preview=1"
	}
	code, body, err := adminDo(ctx, sockPath, http.MethodGet, path, 1<<20)
	if err != nil {
		return AdminStatus{}, err
	}
	if code != http.StatusOK {
		return AdminStatus{}, &adminHTTPError{op: "status", code: code, body: strings.TrimSpace(string(body))}
	}
	var st AdminStatus
	if err := json.Unmarshal(body, &st); err != nil {
		return AdminStatus{}, err
	}
	return st, nil
}

func RequestAdminDrain(ctx context.Context, sockPath string, waitPreview bool, hold time.Duration) (AdminStatus, bool, error) {
	if hold < 0 || hold > maxDrainHold {
		return AdminStatus{}, false, errors.New("invalid hold duration")
	}
	q := url.Values{}
	if waitPreview {
		q.Set("wait_preview", "1")
	}
	if hold != 0 {
		q.Set("hold", hold.String())
	}
	path := "/drain"
	if enc := q.Encode(); enc != "" {
		path += "?" + enc
	}
	code, body, err := adminDo(ctx, sockPath, http.MethodPost, path, 1<<20)
	if err != nil {
		return AdminStatus{}, false, err
	}
	var st AdminStatus
	switch code {
	case http.StatusOK:
		if err := json.Unmarshal(body, &st); err != nil {
			return AdminStatus{}, false, err
		}
		return st, true, nil
	case http.StatusConflict:
		if err := json.Unmarshal(body, &st); err != nil {
			return AdminStatus{}, false, err
		}
		return st, false, nil
	default:
		return AdminStatus{}, false, &adminHTTPError{op: "drain", code: code, body: strings.TrimSpace(string(body))}
	}
}

func requestAdminShutdownPID(ctx context.Context, sockPath string) (int, error) {
	code, body, err := adminDo(ctx, sockPath, http.MethodPost, "/shutdown", 64<<10)
	if err != nil {
		return 0, err
	}
	if code != http.StatusOK {
		return 0, &adminHTTPError{op: "shutdown", code: code, body: strings.TrimSpace(string(body))}
	}
	var res struct {
		PID int `json:"pid"`
	}
	_ = json.Unmarshal(body, &res)
	return res.PID, nil
}

func RequestAdminShutdown(ctx context.Context, sockPath string) error {
	_, err := requestAdminShutdownPID(ctx, sockPath)
	return err
}

func isShutdownWaitRetryErr(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	var httpErr *adminHTTPError
	return errors.As(err, &httpErr)
}

const adminShutdownProbeTimeout = 500 * time.Millisecond

func WaitAdminShutdown(ctx context.Context, sockPath string, timeout time.Duration) error {
	beforeInfo, _ := os.Stat(sockPath)
	pid, err := requestAdminShutdownPID(ctx, sockPath)
	if err != nil {
		return err
	}
	waitCtx, waitCancel := context.WithTimeout(ctx, timeout)
	defer waitCancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for waitCtx.Err() == nil {
		if curInfo, statErr := os.Stat(sockPath); statErr != nil {
			return nil
		} else if beforeInfo != nil && !os.SameFile(beforeInfo, curInfo) {
			return nil
		}
		if pid > 0 {
			probeCtx, probeCancel := context.WithTimeout(waitCtx, adminShutdownProbeTimeout)
			st, stErr := FetchAdminStatus(probeCtx, sockPath, false)
			probeCancel()
			if waitCtx.Err() != nil {
				break
			}
			if stErr != nil {
				if !isShutdownWaitRetryErr(stErr) {
					return nil
				}
			} else if st.PID != 0 && st.PID != pid {
				return nil
			}
		} else {
			conn, dialErr := (&net.Dialer{Timeout: 150 * time.Millisecond}).DialContext(waitCtx, "unix", sockPath)
			if waitCtx.Err() != nil {
				break
			}
			if dialErr != nil {
				if !isShutdownWaitRetryErr(dialErr) {
					return nil
				}
			} else {
				_ = conn.Close()
			}
		}
		select {
		case <-waitCtx.Done():
		case <-tick.C:
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("server did not stop within %s", timeout)
}
