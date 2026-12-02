package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

type Store struct {
	db *db.Client
}

func NewStore(c *db.Client) *Store { return &Store{db: c} }

const issueCols = `id, project, number, title, body, col, position, confidence, assignee, labels, request_id, pr_url,
	created_by, created_at, updated_at, closed_at, gh_repository, gh_number, gh_url, gh_node_id, gh_updated_at,
	gh_synced_at, sync_error`

func scanIssue(r db.Row) (Issue, error) {
	var (
		i        Issue
		col      string
		ghRepo   string
		ghNumber *int
		ghURL    string
		ghNode   string
		ghUpd    *time.Time
		ghSync   *time.Time
	)
	err := r.Scan(&i.ID, &i.Project, &i.Number, &i.Title, &i.Body, &col, &i.Position, &i.Confidence, &i.Assignee,
		&i.Labels, &i.RequestID, &i.PRURL, &i.CreatedBy, &i.CreatedAt, &i.UpdatedAt, &i.ClosedAt, &ghRepo, &ghNumber,
		&ghURL, &ghNode, &ghUpd, &ghSync, &i.SyncError)
	if err != nil {
		return Issue{}, err
	}
	i.Column = Column(col)
	if i.Labels == nil {
		i.Labels = []string{}
	}
	if ghNumber != nil {
		l := &GitHubLink{Repository: ghRepo, Number: *ghNumber, URL: ghURL, NodeID: ghNode}
		if ghUpd != nil {
			l.UpdatedAt = *ghUpd
		}
		if ghSync != nil {
			l.SyncedAt = *ghSync
		}
		i.GitHub = l
	}
	return i, nil
}

type NewIssue struct {
	ID        string
	Project   string
	Title     string
	Body      string
	Column    Column
	Assignee  string
	Labels    []string
	RequestID string
	PRURL     string
	CreatedBy string
	Now       time.Time
	GitHub    *GitHubLink
	Closed    bool
}

func (s *Store) Insert(ctx context.Context, in NewIssue) (Issue, error) {
	if in.Column == "" {
		in.Column = Backlog
	}
	res, err := s.db.Exec(ctx, `INSERT INTO board_sync (project, next_number) VALUES ($1, 2)
		ON CONFLICT (project) DO UPDATE SET next_number = board_sync.next_number + 1
		RETURNING next_number - 1`, in.Project)
	if err != nil {
		return Issue{}, fmt.Errorf("board: allocate number: %w", err)
	}
	var number int
	if err := res.Row(0).Scan(&number); err != nil {
		return Issue{}, err
	}
	var (
		ghRepo, ghURL, ghNode string
		ghNumber              *int
		ghUpd, ghSync         *time.Time
		closed                *time.Time
	)
	if in.GitHub != nil {
		ghRepo, ghURL, ghNode = in.GitHub.Repository, in.GitHub.URL, in.GitHub.NodeID
		n := in.GitHub.Number
		ghNumber = &n
		ghUpd, ghSync = &in.GitHub.UpdatedAt, &in.GitHub.SyncedAt
	}
	if in.Closed {
		closed = &in.Now
	}
	res, err = s.db.Exec(ctx, `INSERT INTO board_issues (id, project, number, title, body, col, position, assignee, labels,
			request_id, pr_url, created_by, created_at, updated_at, closed_at, gh_repository, gh_number, gh_url, gh_node_id,
			gh_updated_at, gh_synced_at)
		VALUES ($1, $2, $3, $4, $5, $6, (SELECT COALESCE(MAX(position), 0) + 1 FROM board_issues WHERE project = $2 AND col = $6),
			$7, $8::jsonb, $9, $10, $11, $12::timestamptz, $12::timestamptz, $13::timestamptz, $14, $15::int, $16, $17,
			$18::timestamptz, $19::timestamptz)
		RETURNING `+issueCols,
		in.ID, in.Project, number, in.Title, in.Body, string(in.Column),
		in.Assignee, labelsArg(in.Labels), in.RequestID, in.PRURL, in.CreatedBy, in.Now, closed, ghRepo, ghNumber, ghURL, ghNode,
		ghUpd, ghSync)
	if err != nil {
		return Issue{}, err
	}
	return scanIssue(res.Row(0))
}

func labelsArg(l []string) json.RawMessage {
	if l == nil {
		l = []string{}
	}
	b, _ := json.Marshal(l)
	return b
}

func (s *Store) Get(ctx context.Context, project, id string) (Issue, error) {
	row, err := s.db.QueryRow(ctx, `SELECT `+issueCols+` FROM board_issues WHERE project = $1 AND id = $2`, project, id)
	if errors.Is(err, db.ErrNotFound) {
		return Issue{}, ErrNotFound
	}
	if err != nil {
		return Issue{}, err
	}
	return scanIssue(row)
}

func (s *Store) ByNumber(ctx context.Context, project string, number int) (Issue, error) {
	row, err := s.db.QueryRow(ctx, `SELECT `+issueCols+` FROM board_issues WHERE project = $1 AND number = $2`, project, number)
	if errors.Is(err, db.ErrNotFound) {
		return Issue{}, ErrNotFound
	}
	if err != nil {
		return Issue{}, err
	}
	return scanIssue(row)
}

func (s *Store) ByGitHub(ctx context.Context, repo string, number int) (Issue, error) {
	row, err := s.db.QueryRow(ctx, `SELECT `+issueCols+` FROM board_issues WHERE gh_repository = $1 AND gh_number = $2`, repo, number)
	if errors.Is(err, db.ErrNotFound) {
		return Issue{}, ErrNotFound
	}
	if err != nil {
		return Issue{}, err
	}
	return scanIssue(row)
}

func (s *Store) List(ctx context.Context, project string) ([]Issue, error) {
	res, err := s.db.Query(ctx, `SELECT `+issueCols+` FROM board_issues WHERE project = $1 ORDER BY col, position, number`, project)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanIssue)
}

type Content struct {
	Title    string
	Body     string
	Labels   []string
	Assignee string
	PRURL    string
}

func (s *Store) SetContent(ctx context.Context, id string, c Content, now time.Time) error {
	res, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET title = $2, body = $3, labels = $4::jsonb, assignee = $5, pr_url = $6,
		updated_at = $7::timestamptz WHERE id = $1`, id, c.Title, c.Body, labelsArg(c.Labels), c.Assignee, c.PRURL, now)
	if err != nil {
		return err
	}
	if res.Affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Place(ctx context.Context, id string, col Column, position float64, closed bool, now time.Time, quiet bool) error {
	res, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET col = $2, position = $3, closed_at = CASE WHEN $4::bool THEN COALESCE(closed_at, $5::timestamptz) ELSE NULL END,
		updated_at = $5::timestamptz,
		gh_synced_at = CASE WHEN $6::bool AND gh_number IS NOT NULL THEN $5::timestamptz ELSE gh_synced_at END
		WHERE id = $1`, id, string(col), position, closed, now, quiet)
	if err != nil {
		return err
	}
	if res.Affected == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) Renumber(ctx context.Context, ids []string) error {
	stmts := make([]db.Stmt, len(ids))
	for i, id := range ids {
		stmts[i] = db.Idem(`UPDATE board_issues SET position = $2 WHERE id = $1`, id, float64(i+1))
	}
	if len(stmts) == 0 {
		return nil
	}
	_, err := s.db.Batch(ctx, stmts...)
	return err
}

func (s *Store) SetConfidence(ctx context.Context, id string, n int) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET confidence = $2 WHERE id = $1 AND confidence <> $2`, id, n)
	return err
}

func (s *Store) SetRequest(ctx context.Context, id, requestID string) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET request_id = $2 WHERE id = $1`, id, requestID)
	return err
}

func (s *Store) SetPR(ctx context.Context, id, url string) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET pr_url = $2 WHERE id = $1`, id, url)
	return err
}

func (s *Store) SetSyncError(ctx context.Context, id, msg string) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET sync_error = $2 WHERE id = $1 AND sync_error <> $2`, id, msg)
	return err
}

func (s *Store) Link(ctx context.Context, id string, l GitHubLink) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET gh_repository = $2, gh_number = $3::int, gh_url = $4, gh_node_id = $5,
		gh_updated_at = $6::timestamptz, gh_synced_at = $7::timestamptz, sync_error = '' WHERE id = $1`,
		id, l.Repository, l.Number, l.URL, l.NodeID, l.UpdatedAt, l.SyncedAt)
	return err
}

func (s *Store) MarkSynced(ctx context.Context, id string, ghUpdated, syncedAt time.Time) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET gh_updated_at = $2::timestamptz, gh_synced_at = $3::timestamptz,
		sync_error = '' WHERE id = $1`, id, ghUpdated, syncedAt)
	return err
}

func (s *Store) Pull(ctx context.Context, id string, c Content, col Column, closed bool, ghUpdated, now time.Time) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues AS bi SET title = $2, body = $3, labels = $4::jsonb, assignee = $5, col = $6,
		closed_at = CASE WHEN $7::bool THEN COALESCE(bi.closed_at, $9::timestamptz) ELSE NULL END,
		position = CASE WHEN bi.col = $6 THEN bi.position ELSE (SELECT COALESCE(MAX(x.position), 0) + 1 FROM board_issues x WHERE x.project = bi.project AND x.col = $6) END,
		updated_at = $9::timestamptz, gh_updated_at = $8::timestamptz, gh_synced_at = $9::timestamptz, sync_error = ''
		WHERE bi.id = $1`, id, c.Title, c.Body, labelsArg(c.Labels), c.Assignee, string(col), closed, ghUpdated, now)
	return err
}

func (s *Store) columnCards(ctx context.Context, project string, col Column, without string) ([]positioned, error) {
	res, err := s.db.Query(ctx, `SELECT id, position FROM board_issues WHERE project = $1 AND col = $2 AND id <> $3 ORDER BY position, number`,
		project, string(col), without)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (positioned, error) {
		var p positioned
		return p, r.Scan(&p.id, &p.position)
	})
}

type positioned struct {
	id       string
	position float64
}

func positionBefore(cards []positioned, before string) (pos float64, renumber bool) {
	idx := len(cards)
	if before != "" {
		if i := slices.IndexFunc(cards, func(p positioned) bool { return p.id == before }); i >= 0 {
			idx = i
		}
	}
	switch {
	case len(cards) == 0:
		return 1, false
	case idx == len(cards):
		return cards[len(cards)-1].position + 1, false
	case idx == 0:
		return cards[0].position - 1, false
	}
	lo, hi := cards[idx-1].position, cards[idx].position
	if hi-lo < 1e-6 {
		return 0, true
	}
	return (lo + hi) / 2, false
}

type SyncState struct {
	Project      string
	Since        *time.Time
	ETag         string
	LastSyncedAt *time.Time
	LastError    string
	RetryAfter   time.Time
}

const syncDoc = "board-sync"

type syncBackoff struct {
	RetryAfter time.Time `json:"retryAfter"`
}

func (s *Store) Sync(ctx context.Context, project string) (SyncState, error) {
	st := SyncState{Project: project}
	row, err := s.db.QueryRow(ctx, `SELECT since, etag, last_synced_at, last_error FROM board_sync WHERE project = $1`, project)
	switch {
	case errors.Is(err, db.ErrNotFound):
	case err != nil:
		return st, err
	default:
		if err := row.Scan(&st.Since, &st.ETag, &st.LastSyncedAt, &st.LastError); err != nil {
			return st, err
		}
	}
	doc, err := s.db.GetDoc(ctx, syncDoc, project)
	switch {
	case errors.Is(err, db.ErrNotFound):
	case err != nil:
		return st, err
	default:
		var b syncBackoff
		if err := doc.Decode(&b); err == nil {
			st.RetryAfter = b.RetryAfter
		}
	}
	return st, nil
}

func (s *Store) SaveSync(ctx context.Context, st SyncState) error {
	if _, err := s.db.ExecIdem(ctx, `INSERT INTO board_sync (project, since, etag, last_synced_at, last_error)
		VALUES ($1, $2::timestamptz, $3, $4::timestamptz, $5)
		ON CONFLICT (project) DO UPDATE SET since = EXCLUDED.since, etag = EXCLUDED.etag,
			last_synced_at = EXCLUDED.last_synced_at, last_error = EXCLUDED.last_error`,
		st.Project, st.Since, st.ETag, st.LastSyncedAt, st.LastError); err != nil {
		return err
	}
	if st.RetryAfter.IsZero() {
		return s.db.DeleteDoc(ctx, syncDoc, st.Project)
	}
	_, err := s.db.PutDoc(ctx, syncDoc, st.Project, syncBackoff{RetryAfter: st.RetryAfter}, db.Any)
	return err
}

type Audit struct {
	ID     int64          `json:"id,omitempty"`
	At     time.Time      `json:"at"`
	By     string         `json:"by"`
	Action string         `json:"action"`
	Issue  string         `json:"issue,omitempty"`
	Number int            `json:"number,omitempty"`
	Detail map[string]any `json:"detail,omitempty"`
}

func auditStream(project string) string { return "board:" + project }

func (s *Store) Record(ctx context.Context, project string, a Audit) error {
	_, err := s.db.AppendLog(ctx, auditStream(project), a)
	return err
}

func (s *Store) AuditOf(ctx context.Context, project, issue string, limit int) ([]Audit, error) {
	res, err := s.db.Query(ctx, `SELECT id, line FROM log_entries WHERE stream = $1 AND line->>'issue' = $2 ORDER BY id DESC LIMIT $3::int`,
		auditStream(project), issue, limit)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, func(r db.Row) (Audit, error) {
		var (
			id   int64
			line json.RawMessage
			a    Audit
		)
		if err := r.Scan(&id, &line); err != nil {
			return a, err
		}
		if err := json.Unmarshal(line, &a); err != nil {
			return a, err
		}
		a.ID = id
		return a, nil
	})
}

const (
	automationDoc = "board-automations"
	cardStateDoc  = "board-card-state"
)

type AutomationSetting struct {
	Enabled   *bool     `json:"enabled,omitempty"`
	UpdatedBy string    `json:"updatedBy,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
	LastRun   time.Time `json:"lastRun,omitempty"`
	LastNote  string    `json:"lastNote,omitempty"`
}

type automationDocBody struct {
	Settings map[string]AutomationSetting `json:"settings"`
}

func (s *Store) Settings(ctx context.Context, project string) (map[string]AutomationSetting, error) {
	doc, err := s.db.GetDoc(ctx, automationDoc, project)
	if errors.Is(err, db.ErrNotFound) {
		return map[string]AutomationSetting{}, nil
	}
	if err != nil {
		return nil, err
	}
	var b automationDocBody
	if err := doc.Decode(&b); err != nil {
		return nil, err
	}
	if b.Settings == nil {
		b.Settings = map[string]AutomationSetting{}
	}
	return b.Settings, nil
}

func (s *Store) UpdateSetting(ctx context.Context, project, key string, fn func(AutomationSetting) AutomationSetting) error {
	_, err := s.db.UpdateDoc(ctx, automationDoc, project, func(cur json.RawMessage, exists bool) (any, error) {
		var b automationDocBody
		if exists {
			if err := json.Unmarshal(cur, &b); err != nil {
				return nil, err
			}
		}
		if b.Settings == nil {
			b.Settings = map[string]AutomationSetting{}
		}
		b.Settings[key] = fn(b.Settings[key])
		return b, nil
	})
	return err
}

type CardState struct {
	FixedSHAs     []string  `json:"fixedShas,omitempty"`
	FixAttempts   int       `json:"fixAttempts,omitempty"`
	LastCommentAt time.Time `json:"lastCommentAt,omitempty"`
	CommentRounds int       `json:"commentRounds,omitempty"`
}

func (s *Store) CardState(ctx context.Context, project, issue string) (CardState, error) {
	var st CardState
	doc, err := s.db.GetDoc(ctx, cardStateDoc, project+"/"+issue)
	if errors.Is(err, db.ErrNotFound) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	return st, doc.Decode(&st)
}

func (s *Store) UpdateCardState(ctx context.Context, project, issue string, fn func(*CardState)) error {
	_, err := s.db.UpdateDoc(ctx, cardStateDoc, project+"/"+issue, func(cur json.RawMessage, exists bool) (any, error) {
		var st CardState
		if exists {
			if err := json.Unmarshal(cur, &st); err != nil {
				return nil, err
			}
		}
		fn(&st)
		return st, nil
	})
	return err
}

func (s *Store) SetAssignee(ctx context.Context, id, assignee string) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE board_issues SET assignee = $2 WHERE id = $1`, id, assignee)
	return err
}
