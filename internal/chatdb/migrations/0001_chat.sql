-- The conversation chat: what people type and what the factory answers. It lives in its own Neon database so it
-- outlives the factory database being down or over its quota.

CREATE TABLE chat_messages (
  pos          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  request_id   text NOT NULL,
  key          text NOT NULL,
  author       text NOT NULL CHECK (author IN ('person', 'factory')),
  turn         int,
  writer       text NOT NULL DEFAULT '',
  body         text NOT NULL,
  sent_at      timestamptz NOT NULL DEFAULT now(),
  took_s       int NOT NULL DEFAULT 0,
  images       jsonb NOT NULL DEFAULT '[]',
  questions    jsonb NOT NULL DEFAULT '[]',
  answers      jsonb NOT NULL DEFAULT '[]',
  delivered_at timestamptz,
  discarded_at timestamptz,
  claimed_at   timestamptz,
  first_try_at timestamptz,
  attempts     int NOT NULL DEFAULT 0,
  last_error   text NOT NULL DEFAULT '',
  UNIQUE (request_id, key)
);

CREATE UNIQUE INDEX chat_messages_turn ON chat_messages (request_id, author, turn) WHERE turn IS NOT NULL;
CREATE INDEX chat_messages_request ON chat_messages (request_id, pos);
CREATE INDEX chat_messages_queue ON chat_messages (pos)
  WHERE author = 'person' AND delivered_at IS NULL AND discarded_at IS NULL;

-- Who may read and write a conversation while the factory database cannot say. A row is written each time the
-- factory database confirmed the session; it expires on its own. session_key is a hash, never the cookie.
CREATE TABLE chat_grants (
  session_key text NOT NULL,
  request_id  text NOT NULL,
  email       text NOT NULL,
  operator    boolean NOT NULL DEFAULT false,
  can_answer  boolean NOT NULL DEFAULT false,
  verified_at timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  PRIMARY KEY (session_key, request_id)
);

CREATE INDEX chat_grants_expiry ON chat_grants (expires_at);
