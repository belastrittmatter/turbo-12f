package uistate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const (
	KindAgent     = "ui-agent"
	KindInboxSent = "inbox-sent"
	KindPrefs     = "user-prefs"
)

var ErrNoConversation = errors.New("conversation not found")

type Store struct{ DB *db.Client }

func Open(c *db.Client) Store { return Store{DB: c} }

type ConvMeta struct {
	Title    string
	Team     string
	Pinned   bool
	Archived bool
}

type Stamp struct {
	Seq      int64
	ModNano  int64
	StateRev int64
	StateAt  int64
}

type Conversation struct {
	ID    string
	Stamp Stamp
	Meta  ConvMeta
}

const convSelect = `
SELECT c.request_id, c.last_seq, coalesce(extract(epoch FROM c.last_event_at) * 1e9, 0)::bigint,
       coalesce(d.rev, 0), coalesce(extract(epoch FROM d.updated_at) * 1e9, 0)::bigint, c.pinned, c.archived, coalesce(c.doc->>'ui_title', ''), c.team
FROM conversations c
LEFT JOIN documents d ON d.kind = 'context-state' AND d.key = c.request_id`

func scanConversation(r db.Row) (Conversation, error) {
	var c Conversation
	err := r.Scan(&c.ID, &c.Stamp.Seq, &c.Stamp.ModNano, &c.Stamp.StateRev, &c.Stamp.StateAt, &c.Meta.Pinned, &c.Meta.Archived, &c.Meta.Title, &c.Meta.Team)
	return c, err
}

func (s Store) Conversations(ctx context.Context) ([]Conversation, error) {
	res, err := s.DB.Query(ctx, convSelect+` ORDER BY c.request_id`)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanConversation)
}

func (s Store) Conversation(ctx context.Context, id string) (c Conversation, ok bool, err error) {
	row, err := s.DB.QueryRow(ctx, convSelect+` WHERE c.request_id = $1`, id)
	if errors.Is(err, db.ErrNotFound) {
		return Conversation{}, false, nil
	}
	if err != nil {
		return Conversation{}, false, err
	}
	c, err = scanConversation(row)
	return c, err == nil, err
}

func (s Store) Meta(ctx context.Context, id string) (ConvMeta, error) {
	c, _, err := s.Conversation(ctx, id)
	return c.Meta, err
}

func (s Store) change(ctx context.Context, id, set string, args ...any) error {
	res, err := s.DB.ExecIdem(ctx, `UPDATE conversations SET `+set+` WHERE request_id = $1 RETURNING request_id`, append([]any{id}, args...)...)
	if err != nil {
		return err
	}
	if res.Len() == 0 {
		return fmt.Errorf("%w: %s", ErrNoConversation, id)
	}
	return nil
}

func (s Store) SetTitle(ctx context.Context, id, title string) error {
	return s.change(ctx, id, `doc = CASE WHEN $2::text = '' THEN doc - 'ui_title' ELSE jsonb_set(doc, '{ui_title}', to_jsonb($2::text)) END`, title)
}

func (s Store) SetPinned(ctx context.Context, id string, pinned bool) error {
	return s.change(ctx, id, `pinned = $2`, pinned)
}

func (s Store) SetArchived(ctx context.Context, id string, archived bool) error {
	return s.change(ctx, id, `archived = $2`, archived)
}

func Load(ctx context.Context, c *db.Client, kind, key string, v any) (found bool, err error) {
	d, err := c.GetDoc(ctx, kind, key)
	if errors.Is(err, db.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, d.Decode(v)
}

func (s Store) Agent(ctx context.Context) (raw json.RawMessage, ok bool, err error) {
	d, err := s.DB.GetDoc(ctx, KindAgent, "")
	if errors.Is(err, db.ErrNotFound) {
		return nil, false, nil
	}
	return d.Data, err == nil, err
}

func (s Store) SetAgent(ctx context.Context, v any) error {
	_, err := s.DB.PutDoc(ctx, KindAgent, "", v, db.Any)
	return err
}

func (s Store) InboxSent(ctx context.Context) (map[string][]string, error) {
	sent := map[string][]string{}
	if _, err := Load(ctx, s.DB, KindInboxSent, "", &sent); err != nil {
		return nil, err
	}
	return sent, nil
}

func (s Store) SaveInboxSent(ctx context.Context, sent map[string][]string) error {
	_, err := s.DB.PutDoc(ctx, KindInboxSent, "", sent, db.Any)
	return err
}

func prefsKey(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

type Footprint struct {
	EvidenceBytes int64
	EvidenceFiles int
	RecordBytes   int64
	RecordFiles   int
}

func (s Store) Footprints(ctx context.Context, ids []string) (map[string]Footprint, error) {
	out := make(map[string]Footprint, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	scopes := make([]string, len(ids))
	for i, id := range ids {
		scopes[i] = "request:" + id
	}
	res, err := s.DB.Query(ctx, `
SELECT substr(scope, 9), starts_with(path, 'evidence/'), coalesce(sum(bytes), 0)::bigint, count(*)::bigint
FROM files WHERE scope = ANY($1::text[]) GROUP BY 1, 2`, db.TextArray(scopes))
	if err != nil {
		return nil, err
	}
	if err := res.Each(func(r db.Row) error {
		var id string
		var evidence bool
		var bytes, n int64
		if err := r.Scan(&id, &evidence, &bytes, &n); err != nil {
			return err
		}
		f := out[id]
		if evidence {
			f.EvidenceBytes, f.EvidenceFiles = bytes, int(n)
		} else {
			f.RecordBytes, f.RecordFiles = f.RecordBytes+bytes, f.RecordFiles+int(n)
		}
		out[id] = f
		return nil
	}); err != nil {
		return nil, err
	}
	res, err = s.DB.Query(ctx, `
SELECT substr(stream, 9), coalesce(sum(octet_length(line)), 0)::bigint
FROM events WHERE stream = ANY($1::text[]) GROUP BY 1`, db.TextArray(scopes))
	if err != nil {
		return nil, err
	}
	return out, res.Each(func(r db.Row) error {
		var id string
		var bytes int64
		if err := r.Scan(&id, &bytes); err != nil {
			return err
		}
		f := out[id]
		f.RecordBytes, f.RecordFiles = f.RecordBytes+bytes, f.RecordFiles+1
		out[id] = f
		return nil
	})
}

const KindSummary = "ui-home-summary"

const summariesTTL = 5 * time.Second

func (s Store) summaries() *db.ReadCache[map[string]json.RawMessage] {
	return db.CacheOf[map[string]json.RawMessage](s.DB, "uistate.summaries")
}

// Summaries are the stored home summaries, as read up to summariesTTL ago: they are KBs per conversation and a page
// asks for them more than once. A summary carries the stamp it was built for, so an older one is never taken for a newer.
// The map is shared: callers read it, never change it.
func (s Store) Summaries(ctx context.Context) (map[string]json.RawMessage, error) {
	out, _, err := s.summaries().Load("all", summariesTTL, func() (map[string]json.RawMessage, bool, error) {
		docs, err := s.DB.ListDocs(ctx, KindSummary, "")
		if err != nil {
			return nil, false, err
		}
		out := make(map[string]json.RawMessage, len(docs))
		for _, d := range docs {
			out[d.Key] = d.Data
		}
		return out, true, nil
	})
	return out, err
}

func (s Store) Summary(ctx context.Context, key string) (raw json.RawMessage, ok bool, err error) {
	d, err := s.DB.GetDoc(ctx, KindSummary, key)
	if errors.Is(err, db.ErrNotFound) {
		return nil, false, nil
	}
	return d.Data, err == nil, err
}

func (s Store) SaveSummary(ctx context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	defer s.summaries().Drop("all")
	_, err = s.DB.ExecIdem(ctx, `
INSERT INTO documents (kind, key, doc) VALUES ($1, $2, $3::jsonb)
ON CONFLICT (kind, key) DO UPDATE SET doc = EXCLUDED.doc, rev = documents.rev + 1, updated_at = now()`, KindSummary, key, json.RawMessage(raw))
	return err
}

func (s Store) DropSummaries(ctx context.Context) error {
	defer s.summaries().Drop("all")
	_, err := s.DB.ExecIdem(ctx, `DELETE FROM documents WHERE kind = $1`, KindSummary)
	return err
}
