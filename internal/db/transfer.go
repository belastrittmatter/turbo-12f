package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	TransferWarnAt     = 0.60
	TransferCriticalAt = 0.85
)

const (
	TransferOK       = "ok"
	TransferWarn     = "warn"
	TransferCritical = "critical"
)

const (
	TransferFromNeon     = "neon"
	TransferFromMeasured = "measured"
)

const (
	EnvNeonAPIKey    = "NEON_API_KEY"
	EnvNeonProjectID = "NEON_PROJECT_ID"
	neonAPIBase      = "https://console.neon.tech/api/v2"
	neonCacheTTL     = 5 * time.Minute
)

// Transfer is the month's network transfer against the plan's allowance. Neon's own figure (Source "neon") counts
// everything its proxy sent, the factory's own count (Source "measured", the db_usage table) only what the factory's
// processes read, so the first is preferred whenever the project's API key is configured.
type Transfer struct {
	MonthBytes  int64
	LimitBytes  int64
	Source      string
	PeriodStart time.Time
	APIError    string
}

func (t Transfer) Fraction() float64 {
	if t.LimitBytes <= 0 {
		return 0
	}
	return float64(t.MonthBytes) / float64(t.LimitBytes)
}

func (t Transfer) Level() string {
	switch f := t.Fraction(); {
	case f >= TransferCriticalAt:
		return TransferCritical
	case f >= TransferWarnAt:
		return TransferWarn
	}
	return TransferOK
}

type NeonAPI struct {
	Key       string
	ProjectID string
	BaseURL   string
	HTTP      *http.Client
}

func NeonAPIFromEnv() (NeonAPI, bool) {
	key, id := strings.TrimSpace(os.Getenv(EnvNeonAPIKey)), strings.TrimSpace(os.Getenv(EnvNeonProjectID))
	return NeonAPI{Key: key, ProjectID: id}, key != "" && id != ""
}

// DataTransfer is the project's public network transfer in Neon's current consumption period, from
// GET /projects/{id}, which every plan may call (the consumption-history endpoints are for paid plans only).
func (n NeonAPI) DataTransfer(ctx context.Context) (bytes int64, periodStart time.Time, err error) {
	base := n.BaseURL
	if base == "" {
		base = neonAPIBase
	}
	hc := n.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/projects/"+url.PathEscape(n.ProjectID), nil)
	if err != nil {
		return 0, time.Time{}, err
	}
	req.Header.Set("Authorization", "Bearer "+n.Key)
	req.Header.Set("Accept", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, time.Time{}, fmt.Errorf("neon api: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("neon api: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return 0, time.Time{}, fmt.Errorf("neon api: HTTP %d", resp.StatusCode)
	}
	var out struct {
		Project struct {
			DataTransferBytes      *int64    `json:"data_transfer_bytes"`
			ConsumptionPeriodStart time.Time `json:"consumption_period_start"`
		} `json:"project"`
	}
	if err := json.Unmarshal(data, &out); err != nil || out.Project.DataTransferBytes == nil {
		return 0, time.Time{}, errors.New("neon api: the project has no data_transfer_bytes")
	}
	return *out.Project.DataTransferBytes, out.Project.ConsumptionPeriodStart, nil
}

// MonthlyTransfer is Neon's figure when api is set and answers, else the factory's own count from db_usage. ok is false
// when neither knows anything yet. Neon's answer is reused for neonCacheTTL, as a page view may ask often.
func MonthlyTransfer(ctx context.Context, c *Client, now time.Time, api *NeonAPI) (t Transfer, ok bool, err error) {
	t.LimitBytes = NeonFreeTransferBytes
	if api != nil {
		bytes, start, aerr := neonTransfer(ctx, c, *api)
		if aerr == nil {
			t.MonthBytes, t.PeriodStart, t.Source = bytes, start, TransferFromNeon
			return t, true, nil
		}
		t.APIError = aerr.Error()
	}
	u, known, err := ReadUsage(ctx, c, now)
	if err != nil || !known {
		return t, false, err
	}
	t.MonthBytes, t.Source = u.MonthBytes, TransferFromMeasured
	return t, true, nil
}

type neonReading struct {
	bytes int64
	start time.Time
}

func neonTransfer(ctx context.Context, c *Client, api NeonAPI) (int64, time.Time, error) {
	r, _, err := CacheOf[neonReading](c, "db.neon-transfer").Load(api.ProjectID, neonCacheTTL, func() (neonReading, bool, error) {
		bytes, start, err := api.DataTransfer(ctx)
		return neonReading{bytes, start}, true, err
	})
	return r.bytes, r.start, err
}
