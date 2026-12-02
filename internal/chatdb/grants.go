package chatdb

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// GrantTTL bounds how long the chat database vouches for a person after the factory database last did. A session
// revoked meanwhile keeps working for at most this long, and only for reading and writing its conversations here.
const GrantTTL = 6 * time.Hour

// Grant is what the factory database last confirmed about a signed-in person.
type Grant struct {
	Email    string
	Operator bool
	Answer   bool
}

// SessionKey is the hash the chat database keeps instead of the session cookie.
func SessionKey(cookie string) string {
	sum := sha256.Sum256([]byte("t12-chat-session:" + cookie))
	return hex.EncodeToString(sum[:])
}

// Remember records a grant for a session on a conversation (request "" is the session alone). It writes only when
// the grant is new, changed, or older than refreshAfter, and prunes long-expired grants when it does.
func (s *Store) Remember(ctx context.Context, sessionKey, request string, g Grant, refreshAfter time.Duration) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	_, err := s.db.Batch(ctx,
		db.S(`INSERT INTO chat_grants (session_key, request_id, email, operator, can_answer, verified_at, expires_at)
VALUES ($1::text, $2::text, $3::text, $4::boolean, $5::boolean, now(), now() + make_interval(secs => $6::int))
ON CONFLICT (session_key, request_id) DO UPDATE SET email = EXCLUDED.email, operator = EXCLUDED.operator, can_answer = EXCLUDED.can_answer,
  verified_at = now(), expires_at = EXCLUDED.expires_at
WHERE chat_grants.verified_at < now() - make_interval(secs => $7::int) OR chat_grants.email <> EXCLUDED.email
  OR chat_grants.operator <> EXCLUDED.operator OR chat_grants.can_answer <> EXCLUDED.can_answer`,
			sessionKey, request, g.Email, g.Operator, g.Answer, int(GrantTTL/time.Second), int(refreshAfter/time.Second)),
		db.S(`DELETE FROM chat_grants WHERE expires_at < now() - interval '1 day'`))
	return err
}

// Granted returns the unexpired grant of a session on a conversation (request "" is the session alone).
func (s *Store) Granted(ctx context.Context, sessionKey, request string) (Grant, bool, error) {
	if err := s.ready(ctx); err != nil {
		return Grant{}, false, err
	}
	res, err := s.db.Query(ctx, `SELECT email, operator, can_answer FROM chat_grants
WHERE session_key = $1::text AND request_id = $2::text AND expires_at > now()`, sessionKey, request)
	if err != nil || res.Len() == 0 {
		return Grant{}, false, err
	}
	var g Grant
	if err := res.Row(0).Scan(&g.Email, &g.Operator, &g.Answer); err != nil {
		return Grant{}, false, err
	}
	return g, true, nil
}

// Forget drops every grant of a session, when it signs out.
func (s *Store) Forget(ctx context.Context, sessionKey string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecIdem(ctx, `DELETE FROM chat_grants WHERE session_key = $1::text`, sessionKey)
	return err
}
