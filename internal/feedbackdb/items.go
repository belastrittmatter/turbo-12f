package feedbackdb

import (
	"context"
	crand "crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

// What a report is made of and how much of it is kept.
const (
	MaxWentWrong = 4000
	MaxGoal      = 2000
	MaxSuggest   = 2000
	MaxContext   = 300
	MaxDetail    = 1000
	MaxImages    = imginput.MaxPerTurn

	// MaxPerHour is how many reports one person may send in an hour.
	MaxPerHour = 10
	RateWindow = time.Hour
)

// A report's triage state: New until an Operator opens it, Seen once read, Done once dealt with.
const (
	StatusNew  = "new"
	StatusSeen = "seen"
	StatusDone = "done"
)

// Statuses are the three states in the order triage shows them.
var Statuses = []string{StatusNew, StatusSeen, StatusDone}

// ErrRateLimited: the person already sent MaxPerHour reports in the last RateWindow.
var ErrRateLimited = errors.New("feedbackdb: too many reports in the last hour")

// FieldError names the field of a report that cannot be kept and says why in words fit for the person.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string { return "feedbackdb: " + e.Field + ": " + e.Message }

// Draft is a report as the person sent it. Key makes a retry harmless: the same Key from the same Email stores one
// report. Context fields (Team … ClientTime) are what the form showed and attached.
type Draft struct {
	Key          string
	Email        string
	Name         string
	Team         string
	Page         string
	Conversation string
	Project      string
	Version      string
	Browser      string
	Detail       string
	ClientTime   time.Time
	WentWrong    string
	Goal         string
	Suggestion   string
}

// Picture is one stored image of a report. Store is "r2" (object feedback/<sha256>) or "db" (feedback_pictures).
type Picture struct {
	Name  string `json:"name"`
	MIME  string `json:"mime"`
	Bytes int    `json:"bytes"`
	SHA   string `json:"sha"`
	Store string `json:"store"`
}

// Item is a stored report.
type Item struct {
	ID           int64
	Key          string
	Email        string
	Name         string
	Team         string
	Page         string
	Conversation string
	Project      string
	Version      string
	Browser      string
	Detail       string
	ClientTime   time.Time
	WentWrong    string
	Goal         string
	Suggestion   string
	Status       string
	StatusBy     string
	Pictures     []Picture
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const (
	storeDB = "db"
	storeR2 = "r2"
)

// ObjectKey is where a picture lives in the R2 bucket.
func ObjectKey(sha string) string { return "feedback/" + sha }

func clip(s string, max int) string {
	s = strings.ToValidUTF8(strings.TrimSpace(s), "")
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

func (d *Draft) clean() error {
	d.WentWrong, d.Goal, d.Suggestion = strings.TrimSpace(d.WentWrong), strings.TrimSpace(d.Goal), strings.TrimSpace(d.Suggestion)
	switch {
	case d.WentWrong == "":
		return &FieldError{"wentWrong", "Say what went wrong."}
	case utf8.RuneCountInString(d.WentWrong) > MaxWentWrong:
		return &FieldError{"wentWrong", fmt.Sprintf("Keep it under %d characters.", MaxWentWrong)}
	case d.Goal == "":
		return &FieldError{"goal", "Say what you were trying to do."}
	case utf8.RuneCountInString(d.Goal) > MaxGoal:
		return &FieldError{"goal", fmt.Sprintf("Keep it under %d characters.", MaxGoal)}
	case utf8.RuneCountInString(d.Suggestion) > MaxSuggest:
		return &FieldError{"suggestion", fmt.Sprintf("Keep it under %d characters.", MaxSuggest)}
	case strings.TrimSpace(d.Email) == "":
		return errors.New("feedbackdb: a report needs the person who sent it")
	}
	d.WentWrong, d.Goal, d.Suggestion = strings.ToValidUTF8(d.WentWrong, ""), strings.ToValidUTF8(d.Goal, ""), strings.ToValidUTF8(d.Suggestion, "")
	for _, f := range []*string{&d.Name, &d.Team, &d.Page, &d.Conversation, &d.Project, &d.Version, &d.Browser} {
		*f = clip(*f, MaxContext)
	}
	d.Detail = clip(d.Detail, MaxDetail)
	d.Key = clip(d.Key, 64)
	if d.Key == "" {
		var b [8]byte
		_, _ = crand.Read(b[:])
		d.Key = "f-" + hex.EncodeToString(b[:])
	}
	return nil
}

const itemCols = `id, key, email, display_name, team, page, conversation, project, version, browser, detail, client_time,
  went_wrong, goal, suggestion, status, status_by, images, created_at, updated_at`

func scanItem(r db.Row) (Item, error) {
	var (
		it   Item
		ct   *time.Time
		imgs json.RawMessage
	)
	if err := r.Scan(&it.ID, &it.Key, &it.Email, &it.Name, &it.Team, &it.Page, &it.Conversation, &it.Project, &it.Version, &it.Browser, &it.Detail, &ct,
		&it.WentWrong, &it.Goal, &it.Suggestion, &it.Status, &it.StatusBy, &imgs, &it.CreatedAt, &it.UpdatedAt); err != nil {
		return Item{}, err
	}
	if ct != nil {
		it.ClientTime = *ct
	}
	if len(imgs) > 0 {
		if err := json.Unmarshal(imgs, &it.Pictures); err != nil {
			return Item{}, fmt.Errorf("feedbackdb: report %d pictures: %w", it.ID, err)
		}
	}
	return it, nil
}

func (s *Store) existing(ctx context.Context, email, key string) (Item, bool, error) {
	res, err := s.db.Query(ctx, `SELECT `+itemCols+` FROM feedback_items WHERE email = $1::text AND key = $2::text`, email, key)
	if err != nil || res.Len() == 0 {
		return Item{}, false, err
	}
	it, err := scanItem(res.Row(0))
	return it, err == nil, err
}

// Post stores a report with its pictures (already validated by imginput) and returns it. Sending the same Key again
// returns the first report without storing anything. A person over MaxPerHour gets ErrRateLimited; a report missing
// its required words gets a *FieldError.
func (s *Store) Post(ctx context.Context, d Draft, images []imginput.Input) (Item, error) {
	if err := d.clean(); err != nil {
		return Item{}, err
	}
	if err := imginput.ValidateBatchCount(len(images)); err != nil {
		return Item{}, &FieldError{"images", err.Error()}
	}
	if err := s.ready(ctx); err != nil {
		return Item{}, err
	}
	if it, ok, err := s.existing(ctx, d.Email, d.Key); err != nil || ok {
		return it, err
	}
	res, err := s.db.Query(ctx, `SELECT count(*) FROM feedback_items WHERE email = $1::text AND created_at > now() - make_interval(secs => $2::int)`,
		d.Email, int(RateWindow/time.Second))
	if err != nil {
		return Item{}, err
	}
	var recent int
	if err := res.Row(0).Scan(&recent); err != nil {
		return Item{}, err
	}
	if recent >= MaxPerHour {
		return Item{}, ErrRateLimited
	}
	pics := make([]Picture, 0, len(images))
	for _, im := range images {
		p, err := s.putPicture(ctx, im)
		if err != nil {
			return Item{}, err
		}
		pics = append(pics, p)
	}
	var clientTime *time.Time
	if !d.ClientTime.IsZero() {
		clientTime = &d.ClientTime
	}
	imgJSON, err := json.Marshal(pics)
	if err != nil {
		return Item{}, err
	}
	out, err := s.db.Batch(ctx,
		db.S(`INSERT INTO feedback_items (key, email, display_name, team, page, conversation, project, version, browser, detail, client_time, went_wrong, goal, suggestion, images)
VALUES ($1::text, $2::text, $3::text, $4::text, $5::text, $6::text, $7::text, $8::text, $9::text, $10::text, $11::timestamptz, $12::text, $13::text, $14::text, $15::jsonb)
ON CONFLICT (email, key) DO NOTHING`, d.Key, d.Email, d.Name, d.Team, d.Page, d.Conversation, d.Project, d.Version, d.Browser, d.Detail, clientTime, d.WentWrong, d.Goal, d.Suggestion, json.RawMessage(imgJSON)),
		db.S(`SELECT `+itemCols+` FROM feedback_items WHERE email = $1::text AND key = $2::text`, d.Email, d.Key))
	if err != nil {
		return Item{}, err
	}
	if out[1].Len() == 0 {
		return Item{}, db.ErrNotFound
	}
	return scanItem(out[1].Row(0))
}

func (s *Store) putPicture(ctx context.Context, im imginput.Input) (Picture, error) {
	if !imginput.IsValidMIME(im.MIMEType) || len(im.Data) == 0 || len(im.Data) > imginput.MaxBytes {
		return Picture{}, &FieldError{"images", im.Name + " is not an image that can be kept."}
	}
	sha := db.BlobHash(im.Data)
	p := Picture{Name: im.Name, MIME: im.MIMEType, Bytes: len(im.Data), SHA: sha, Store: storeDB}
	if s.objects != nil {
		p.Store = storeR2
		return p, s.objects.Put(ctx, ObjectKey(sha), im.Data)
	}
	_, err := s.db.ExecIdem(ctx, `INSERT INTO feedback_pictures (sha256, data) VALUES ($1::text, $2::bytea) ON CONFLICT (sha256) DO NOTHING`, sha, im.Data)
	return p, err
}

// Picture returns the bytes of the n-th picture (from 0) of report id, checked against the hash it is named by.
func (s *Store) Picture(ctx context.Context, id int64, n int) (Picture, []byte, error) {
	it, err := s.Get(ctx, id)
	if err != nil {
		return Picture{}, nil, err
	}
	if n < 0 || n >= len(it.Pictures) {
		return Picture{}, nil, db.ErrNotFound
	}
	p := it.Pictures[n]
	var data []byte
	switch p.Store {
	case storeR2:
		if s.objects == nil {
			return Picture{}, nil, fmt.Errorf("feedbackdb: picture %s is in the R2 bucket and this process has none configured (%s and the rest)", p.SHA, db.EnvR2Bucket)
		}
		data, err = s.objects.Get(ctx, ObjectKey(p.SHA))
	default:
		data, err = s.storedPicture(ctx, p.SHA)
	}
	if err != nil {
		return Picture{}, nil, err
	}
	if db.BlobHash(data) != p.SHA {
		return Picture{}, nil, fmt.Errorf("feedbackdb: picture %s does not match its hash", p.SHA)
	}
	return p, data, nil
}

// storedPicture reads a picture kept in feedback_pictures. It comes back as base64 without line breaks: two thirds of
// what bytea's hex would cost in transfer.
func (s *Store) storedPicture(ctx context.Context, sha string) ([]byte, error) {
	row, err := s.db.QueryRow(ctx, `SELECT replace(encode(data, 'base64'), E'\n', '') FROM feedback_pictures WHERE sha256 = $1::text`, sha)
	if err != nil {
		return nil, err
	}
	var b64 string
	if err := row.Scan(&b64); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(b64)
}

// Get is one report, or db.ErrNotFound.
func (s *Store) Get(ctx context.Context, id int64) (Item, error) {
	if err := s.ready(ctx); err != nil {
		return Item{}, err
	}
	row, err := s.db.QueryRow(ctx, `SELECT `+itemCols+` FROM feedback_items WHERE id = $1::bigint`, id)
	if err != nil {
		return Item{}, err
	}
	return scanItem(row)
}

// List is the reports with the given status ("" for all of them), newest first, at most limit.
func (s *Store) List(ctx context.Context, status string, limit int) ([]Item, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	res, err := s.db.Query(ctx, `SELECT `+itemCols+` FROM feedback_items WHERE ($1::text = '' OR status = $1::text) ORDER BY id DESC LIMIT $2::int`, status, limit)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanItem)
}

// Counts is how many reports each status holds.
func (s *Store) Counts(ctx context.Context) (map[string]int, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	res, err := s.db.Query(ctx, `SELECT status, count(*) FROM feedback_items GROUP BY status`)
	if err != nil {
		return nil, err
	}
	out := map[string]int{StatusNew: 0, StatusSeen: 0, StatusDone: 0}
	for i := range res.Len() {
		var st string
		var n int
		if err := res.Row(i).Scan(&st, &n); err != nil {
			return nil, err
		}
		out[st] = n
	}
	return out, nil
}

// SetStatus moves a report to status on behalf of by, and returns it; db.ErrNotFound when there is no such report.
func (s *Store) SetStatus(ctx context.Context, id int64, status, by string) (Item, error) {
	if status != StatusNew && status != StatusSeen && status != StatusDone {
		return Item{}, &FieldError{"status", "Status is new, seen or done."}
	}
	if err := s.ready(ctx); err != nil {
		return Item{}, err
	}
	res, err := s.db.Query(ctx, `UPDATE feedback_items SET status = $2::text, status_by = $3::text, updated_at = now() WHERE id = $1::bigint RETURNING `+itemCols, id, status, by)
	if err != nil {
		return Item{}, err
	}
	if res.Len() == 0 {
		return Item{}, db.ErrNotFound
	}
	return scanItem(res.Row(0))
}
