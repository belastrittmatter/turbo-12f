package chatdb

import (
	"context"
	crand "crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const (
	FromPerson  = "person"
	FromFactory = "factory"
)

// Delivery is where a person's message stands on its way into the factory.
type Delivery string

const (
	// Delivered: the factory has it (or it came from the factory). The zero value, so a reply needs no state.
	Delivered Delivery = ""
	// Queued: stored here, not yet handed to the factory.
	Queued Delivery = "queued"
	// Failed: the factory refused it MaxAttempts times; it stays in the transcript and is no longer retried.
	Failed Delivery = "failed"
)

const (
	// MaxAttempts counts only attempts the factory answered with a refusal; a factory that is down costs none.
	MaxAttempts = 8
	// ClaimLease is how long a delivery attempt owns a message before another process may take it over.
	ClaimLease = 2 * time.Minute
)

// Image is a picture attached to a message. The bytes stay in the factory; File names the evidence file.
type Image struct {
	Name     string `json:"name"`
	MIMEType string `json:"mimeType"`
	Bytes    int    `json:"bytes"`
	File     string `json:"file"`
}

// Message is one line of the transcript.
type Message struct {
	Pos       int64
	Request   string
	Key       string
	From      string
	Turn      int
	Writer    string
	Text      string
	At        time.Time
	Took      int64
	Images    json.RawMessage
	Questions json.RawMessage
	Answers   json.RawMessage
	Delivery  Delivery
	Attempts  int
	FirstTry  time.Time
	LastError string
}

// Draft is a message a person just wrote.
type Draft struct {
	Request string
	// Key makes posting idempotent: the same key in the same conversation stores one message. Empty gets a fresh one.
	Key    string
	Writer string
	Text   string
	At     time.Time
}

const messageCols = `pos, request_id, key, author, coalesce(turn, 0), writer, body, sent_at, took_s, images, questions, answers,
  delivered_at IS NOT NULL, attempts, coalesce(first_try_at, 'epoch'::timestamptz), last_error`

func scanMessage(r db.Row) (Message, error) {
	var (
		m         Message
		delivered bool
	)
	if err := r.Scan(&m.Pos, &m.Request, &m.Key, &m.From, &m.Turn, &m.Writer, &m.Text, &m.At, &m.Took, &m.Images, &m.Questions, &m.Answers,
		&delivered, &m.Attempts, &m.FirstTry, &m.LastError); err != nil {
		return Message{}, err
	}
	switch {
	case delivered || m.From == FromFactory:
		m.Delivery = Delivered
	case m.Attempts >= MaxAttempts:
		m.Delivery = Failed
	default:
		m.Delivery = Queued
	}
	return m, nil
}

func newKey() string {
	var b [8]byte
	_, _ = crand.Read(b[:])
	return "m-" + hex.EncodeToString(b[:])
}

// Post stores a person's message, not yet delivered. Posting the same Key twice returns the first message.
func (s *Store) Post(ctx context.Context, d Draft) (Message, error) {
	if err := s.ready(ctx); err != nil {
		return Message{}, err
	}
	if d.Request == "" || d.Text == "" {
		return Message{}, errors.New("chatdb: a message needs a conversation and text")
	}
	if d.Key == "" {
		d.Key = newKey()
	}
	if d.At.IsZero() {
		d.At = time.Now()
	}
	res, err := s.db.Batch(ctx,
		db.S(`INSERT INTO chat_messages (request_id, key, author, writer, body, sent_at) VALUES ($1::text, $2::text, 'person', $3::text, $4::text, $5::timestamptz)
ON CONFLICT (request_id, key) DO NOTHING`, d.Request, d.Key, d.Writer, d.Text, d.At),
		db.S(`SELECT `+messageCols+` FROM chat_messages WHERE request_id = $1::text AND key = $2::text`, d.Request, d.Key))
	if err != nil {
		return Message{}, err
	}
	if res[1].Len() == 0 {
		return Message{}, db.ErrNotFound
	}
	return scanMessage(res[1].Row(0))
}

// Transcript is the conversation in reading order: by turn, the person before the factory's reply, and messages the
// factory has not numbered yet (queued ones) last, in the order they were written.
func (s *Store) Transcript(ctx context.Context, request string) ([]Message, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	res, err := s.db.Query(ctx, `SELECT `+messageCols+` FROM chat_messages WHERE request_id = $1::text AND discarded_at IS NULL
ORDER BY turn NULLS LAST, CASE author WHEN 'person' THEN 0 ELSE 1 END, pos`, request)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanMessage)
}

// Queued lists a conversation's messages that the factory has not taken yet, oldest first, failed ones included.
func (s *Store) Queued(ctx context.Context, request string) ([]Message, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	res, err := s.db.Query(ctx, `SELECT `+messageCols+` FROM chat_messages
WHERE request_id = $1::text AND author = 'person' AND delivered_at IS NULL AND discarded_at IS NULL ORDER BY pos`, request)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanMessage)
}

// AdoptWindow is how long a message the factory took may wait for its turn number before Unplaced stops showing it.
const AdoptWindow = time.Hour

// Unplaced lists, oldest first, a conversation's messages the factory's own transcript does not hold yet: the queued
// and failed ones, and the ones it took that Mirror has not matched with a turn (a worker may still be running).
func (s *Store) Unplaced(ctx context.Context, request string) ([]Message, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	res, err := s.db.Query(ctx, `SELECT `+messageCols+` FROM chat_messages
WHERE request_id = $1::text AND author = 'person' AND turn IS NULL AND discarded_at IS NULL
  AND (delivered_at IS NULL OR delivered_at > now() - make_interval(secs => $2::int)) ORDER BY pos`, request, int(AdoptWindow/time.Second))
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanMessage)
}

// Has reports whether the chat database holds any message of the conversation.
func (s *Store) Has(ctx context.Context, request string) (bool, error) {
	if err := s.ready(ctx); err != nil {
		return false, err
	}
	res, err := s.db.Query(ctx, `SELECT 1 FROM chat_messages WHERE request_id = $1::text AND discarded_at IS NULL LIMIT 1`, request)
	if err != nil {
		return false, err
	}
	return res.Len() > 0, nil
}

// Entry is one message as the factory records it: a turn of the person, or of the factory.
type Entry struct {
	From      string
	Turn      int
	Writer    string
	Text      string
	At        time.Time
	Took      int64
	Images    json.RawMessage
	Questions json.RawMessage
	Answers   json.RawMessage
}

// Mirror copies the factory's transcript of one conversation into the chat database, in one transaction. It is
// idempotent: a turn already here is updated only when it changed, and changed counts the rows written. A person's entry first adopts the message that was
// queued here with the same words and whose delivery was tried, so a message typed offline is not shown twice.
func (s *Store) Mirror(ctx context.Context, request string, entries []Entry) (changed int, err error) {
	if len(entries) == 0 {
		return 0, nil
	}
	if err := s.ready(ctx); err != nil {
		return 0, err
	}
	var stmts []db.Stmt
	for _, e := range entries {
		if e.Turn <= 0 || (e.From != FromPerson && e.From != FromFactory) {
			return 0, fmt.Errorf("chatdb: cannot mirror %s turn %d of %s", e.From, e.Turn, request)
		}
		at := e.At
		if at.IsZero() {
			// the factory did not time it (the page shows 0 too); a fixed value keeps a re-run from rewriting the row
			at = time.Unix(0, 0)
		}
		if e.From == FromPerson {
			stmts = append(stmts, db.S(`UPDATE chat_messages SET turn = $2::int, images = coalesce($4::jsonb, '[]'), answers = coalesce($5::jsonb, '[]'),
  took_s = $6::int, delivered_at = coalesce(delivered_at, now()), claimed_at = NULL
WHERE pos = (SELECT q.pos FROM chat_messages q
  WHERE q.request_id = $1::text AND q.author = 'person' AND q.turn IS NULL AND q.discarded_at IS NULL AND q.first_try_at IS NOT NULL AND q.body = $3::text
    AND NOT EXISTS (SELECT 1 FROM chat_messages t WHERE t.request_id = $1::text AND t.author = 'person' AND t.turn = $2::int)
  ORDER BY q.pos LIMIT 1)`, request, e.Turn, e.Text, e.Images, e.Answers, e.Took))
		}
		stmts = append(stmts, db.S(`INSERT INTO chat_messages (request_id, key, author, turn, writer, body, sent_at, took_s, images, questions, answers, delivered_at)
VALUES ($1::text, $2::text, $3::text, $4::int, $5::text, $6::text, $7::timestamptz, $8::int, coalesce($9::jsonb, '[]'), coalesce($10::jsonb, '[]'), coalesce($11::jsonb, '[]'), now())
ON CONFLICT (request_id, author, turn) WHERE turn IS NOT NULL DO UPDATE SET
  writer = coalesce(nullif(chat_messages.writer, ''), EXCLUDED.writer),
  body = EXCLUDED.body,
  sent_at = CASE WHEN chat_messages.author = 'factory' THEN EXCLUDED.sent_at ELSE chat_messages.sent_at END,
  took_s = EXCLUDED.took_s, images = EXCLUDED.images, questions = EXCLUDED.questions, answers = EXCLUDED.answers,
  delivered_at = coalesce(chat_messages.delivered_at, EXCLUDED.delivered_at)
WHERE chat_messages.body IS DISTINCT FROM EXCLUDED.body OR chat_messages.took_s IS DISTINCT FROM EXCLUDED.took_s
  OR chat_messages.images IS DISTINCT FROM EXCLUDED.images OR chat_messages.questions IS DISTINCT FROM EXCLUDED.questions
  OR chat_messages.answers IS DISTINCT FROM EXCLUDED.answers OR chat_messages.delivered_at IS NULL
  OR (chat_messages.author = 'factory' AND chat_messages.sent_at IS DISTINCT FROM EXCLUDED.sent_at)`,
			request, e.From[:1]+strconv.Itoa(e.Turn), e.From, e.Turn, e.Writer, e.Text, at, e.Took, e.Images, e.Questions, e.Answers))
	}
	res, err := s.db.Batch(ctx, stmts...)
	for _, r := range res {
		changed += int(r.Affected)
	}
	return changed, err
}

// Pending lists, oldest first, the messages waiting to be handed to the factory and not owned by a running attempt.
func (s *Store) Pending(ctx context.Context, limit int) ([]Message, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	res, err := s.db.Query(ctx, `SELECT `+messageCols+` FROM chat_messages
WHERE author = 'person' AND delivered_at IS NULL AND discarded_at IS NULL AND attempts < $1::int
  AND (claimed_at IS NULL OR claimed_at < now() - make_interval(secs => $2::int))
ORDER BY pos LIMIT $3::int`, MaxAttempts, int(ClaimLease/time.Second), limit)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanMessage)
}

// Claim takes ownership of delivering m. ok is false when it is already delivered, discarded, or owned by another
// attempt; the returned message carries the attempt count and the time of the first try.
func (s *Store) Claim(ctx context.Context, m Message) (claimed Message, ok bool, err error) {
	res, err := s.db.Exec(ctx, `UPDATE chat_messages SET claimed_at = now(), first_try_at = coalesce(first_try_at, now()), attempts = attempts + 1
WHERE request_id = $1::text AND key = $2::text AND author = 'person' AND delivered_at IS NULL AND discarded_at IS NULL
  AND (claimed_at IS NULL OR claimed_at < now() - make_interval(secs => $3::int))
RETURNING `+messageCols, m.Request, m.Key, int(ClaimLease/time.Second))
	if err != nil {
		return Message{}, false, err
	}
	if res.Len() == 0 {
		return Message{}, false, nil
	}
	claimed, err = scanMessage(res.Row(0))
	return claimed, err == nil, err
}

func (s *Store) markDelivered(ctx context.Context, m Message) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE chat_messages SET delivered_at = coalesce(delivered_at, now()), claimed_at = NULL, last_error = ''
WHERE request_id = $1::text AND key = $2::text`, m.Request, m.Key)
	return err
}

// release gives a message back. A failure that only says the factory is down does not count as an attempt.
func (s *Store) release(ctx context.Context, m Message, cause error) error {
	_, err := s.db.Exec(ctx, `UPDATE chat_messages SET claimed_at = NULL, last_error = $3::text,
  attempts = CASE WHEN $4::boolean THEN greatest(attempts - 1, 0) ELSE attempts END
WHERE request_id = $1::text AND key = $2::text AND delivered_at IS NULL`, m.Request, m.Key, cause.Error(), Down(cause))
	return err
}

// Discard removes a queued message that the factory will never take, so it stops showing in the transcript.
func (s *Store) Discard(ctx context.Context, m Message, cause error) error {
	_, err := s.db.ExecIdem(ctx, `UPDATE chat_messages SET discarded_at = now(), claimed_at = NULL, last_error = $3::text
WHERE request_id = $1::text AND key = $2::text AND delivered_at IS NULL`, m.Request, m.Key, cause.Error())
	return err
}

// Sender hands one message to the factory. It must be safe to call again for a message whose earlier call died
// half-way: Message.Attempts > 1 and Message.FirstTry say that a try may already have landed.
type Sender func(ctx context.Context, m Message) error

// Deliver hands m to the factory exactly once at a time: it claims the message, calls send, and marks it delivered
// when send succeeds or gives the claim back when it fails. delivered is false, with a nil error, when another
// attempt owns the message or it is already delivered.
func (s *Store) Deliver(ctx context.Context, m Message, send Sender) (delivered bool, err error) {
	cm, ok, err := s.Claim(ctx, m)
	if err != nil || !ok {
		return false, err
	}
	if sendErr := send(ctx, cm); sendErr != nil {
		rel, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_ = s.release(rel, cm, sendErr)
		return false, sendErr
	}
	mark, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return true, s.markDelivered(mark, cm)
}

// Drain delivers every queued message, oldest first. A conversation whose message fails is skipped for the rest of
// the pass so its messages arrive in order, and a pass stops at the first error that says the factory is down. It
// returns how many were delivered.
func (s *Store) Drain(ctx context.Context, send Sender) (int, error) {
	queued, err := s.Pending(ctx, 50)
	if err != nil {
		return 0, err
	}
	var (
		done    int
		stalled = map[string]bool{}
	)
	for _, m := range queued {
		if stalled[m.Request] {
			continue
		}
		ok, err := s.Deliver(ctx, m, send)
		if ok {
			done++
		}
		if err != nil {
			if Down(err) {
				return done, err
			}
			stalled[m.Request] = true
		}
	}
	return done, nil
}
