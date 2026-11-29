// Package uistate keeps what the web UI remembers in Postgres: what a person decided about a conversation (title,
// pin, archive), the agent the UI starts jobs with, the inbox mails already sent, each user's own preferences and
// the logs of the jobs the UI started. Nothing here touches the disk.
package uistate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// Document kinds.
const (
	KindAgent     = "ui-agent"
	KindInboxSent = "inbox-sent"
	KindPrefs     = "user-prefs"
)

// ErrNoConversation is what a change to a conversation that does not exist reports.
var ErrNoConversation = errors.New("conversation not found")

// Store is the UI's state in one database.
type Store struct{ DB *db.Client }

// Open returns the store on c.
func Open(c *db.Client) Store { return Store{DB: c} }

// ConvMeta is what a person decides about a conversation without touching the factory's record: a title of their
// own, a pin that lifts it to the top of its list, and an archive flag that tucks it away. Pinned and Archived are
// columns of conversations; the title is conversations.doc.ui_title, because conversations.title is the title the
// request was opened with.
type ConvMeta struct {
	Title    string
	Pinned   bool
	Archived bool
}

// Stamp says what a conversation's cached summary was built from: the last event of its log and the revision of
// its context state. A summary is current while the stamp is the same.
type Stamp struct {
	Seq      int64
	ModNano  int64
	StateRev int64
	// StateAt is when the context state was last written (Unix ns); with StateRev it tells a state that was deleted and
	// written again from the one cached.
	StateAt int64
}

// Conversation is one row of the home listing: the stamp of its summary and its ConvMeta.
type Conversation struct {
	ID    string
	Stamp Stamp
	Meta  ConvMeta
}

const convSelect = `
SELECT c.request_id, c.last_seq, coalesce(extract(epoch FROM c.last_event_at) * 1e9, 0)::bigint,
       coalesce(d.rev, 0), coalesce(extract(epoch FROM d.updated_at) * 1e9, 0)::bigint, c.pinned, c.archived, coalesce(c.doc->>'ui_title', '')
FROM conversations c
LEFT JOIN documents d ON d.kind = 'context-state' AND d.key = c.request_id`

func scanConversation(r db.Row) (Conversation, error) {
	var c Conversation
	err := r.Scan(&c.ID, &c.Stamp.Seq, &c.Stamp.ModNano, &c.Stamp.StateRev, &c.Stamp.StateAt, &c.Meta.Pinned, &c.Meta.Archived, &c.Meta.Title)
	return c, err
}

// Conversations lists every conversation with its stamp and metadata, sorted by id, in one request.
func (s Store) Conversations(ctx context.Context) ([]Conversation, error) {
	res, err := s.DB.Query(ctx, convSelect+` ORDER BY c.request_id`)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanConversation)
}

// Conversation reads one conversation's stamp and metadata; ok is false when it does not exist.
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

// Meta reads a conversation's metadata. A conversation that does not exist has none.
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

// SetTitle gives the conversation a title of its own; an empty title restores the automatic one.
func (s Store) SetTitle(ctx context.Context, id, title string) error {
	return s.change(ctx, id, `doc = CASE WHEN $2::text = '' THEN doc - 'ui_title' ELSE jsonb_set(doc, '{ui_title}', to_jsonb($2::text)) END`, title)
}

// SetPinned pins or unpins the conversation.
func (s Store) SetPinned(ctx context.Context, id string, pinned bool) error {
	return s.change(ctx, id, `pinned = $2`, pinned)
}

// SetArchived archives or restores the conversation.
func (s Store) SetArchived(ctx context.Context, id string, archived bool) error {
	return s.change(ctx, id, `archived = $2`, archived)
}

// Load reads a document into v; found is false when it does not exist.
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

// Agent returns the agent setting as stored; ok is false when none was chosen.
func (s Store) Agent(ctx context.Context) (raw json.RawMessage, ok bool, err error) {
	d, err := s.DB.GetDoc(ctx, KindAgent, "")
	if errors.Is(err, db.ErrNotFound) {
		return nil, false, nil
	}
	return d.Data, err == nil, err
}

// SetAgent stores the agent setting.
func (s Store) SetAgent(ctx context.Context, v any) error {
	_, err := s.DB.PutDoc(ctx, KindAgent, "", v, db.Any)
	return err
}

// InboxSent is, per user, the keys of the inbox items already mailed.
func (s Store) InboxSent(ctx context.Context) (map[string][]string, error) {
	sent := map[string][]string{}
	if _, err := Load(ctx, s.DB, KindInboxSent, "", &sent); err != nil {
		return nil, err
	}
	return sent, nil
}

// SaveInboxSent replaces the record of what was mailed.
func (s Store) SaveInboxSent(ctx context.Context, sent map[string][]string) error {
	_, err := s.DB.PutDoc(ctx, KindInboxSent, "", sent, db.Any)
	return err
}

// Audience is which way a user reads overviews: for the person who asked for the work, or for the people who run it.
type Audience string

const (
	AudienceClient  Audience = "client"
	AudienceFactory Audience = "factory"
)

// ParseAudience accepts the two views and nothing else.
func ParseAudience(s string) (Audience, bool) {
	a := Audience(strings.TrimSpace(s))
	return a, a == AudienceClient || a == AudienceFactory
}

func prefsKey(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// Audience reads the user's chosen view; "" when they never chose one.
func (s Store) Audience(ctx context.Context, email string) (Audience, error) {
	var p struct {
		Audience Audience `json:"audience"`
	}
	if _, err := Load(ctx, s.DB, KindPrefs, prefsKey(email), &p); err != nil {
		return "", err
	}
	if a, ok := ParseAudience(string(p.Audience)); ok {
		return a, nil
	}
	return "", nil
}

// SetAudience records the user's chosen view, keeping their other preferences.
func (s Store) SetAudience(ctx context.Context, email string, a Audience) error {
	_, err := s.DB.UpdateDoc(ctx, KindPrefs, prefsKey(email), func(cur json.RawMessage, exists bool) (any, error) {
		prefs := map[string]json.RawMessage{}
		if exists {
			if err := json.Unmarshal(cur, &prefs); err != nil {
				return nil, err
			}
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		prefs["audience"] = raw
		return prefs, nil
	})
	return err
}

// Footprint is what one conversation takes in the database: its evidence files, and its other files plus its event log.
type Footprint struct {
	EvidenceBytes int64
	EvidenceFiles int
	RecordBytes   int64
	RecordFiles   int
}

// Footprints measures the conversations in ids with two queries.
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

// KindSummary is the documents kind of the home page's derived summaries (one per conversation, one per release gate).
// Every one carries the stamp it was computed for and is only used while that stamp is current, so the documents can
// be deleted at any time: the next page recomputes them.
const KindSummary = "ui-home-summary"

// Summaries reads every stored summary, by key, in one request.
func (s Store) Summaries(ctx context.Context) (map[string]json.RawMessage, error) {
	docs, err := s.DB.ListDocs(ctx, KindSummary, "")
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(docs))
	for _, d := range docs {
		out[d.Key] = d.Data
	}
	return out, nil
}

// SaveSummary stores a summary under key, replacing the one there.
func (s Store) SaveSummary(ctx context.Context, key string, v any) error {
	_, err := s.DB.PutDoc(ctx, KindSummary, key, v, db.Any)
	return err
}

// DropSummaries deletes every stored summary, so that the pages build them again.
func (s Store) DropSummaries(ctx context.Context) error {
	_, err := s.DB.ExecIdem(ctx, `DELETE FROM documents WHERE kind = $1`, KindSummary)
	return err
}
