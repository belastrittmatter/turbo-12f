-- Feedback: what people report from the factory's Feedback button. It lives in a Neon database of its own so a report
-- about a broken factory still reaches us while the factory database is down or over its quota.

CREATE TABLE feedback_items (
  id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  key          text NOT NULL,
  email        text NOT NULL,
  display_name text NOT NULL DEFAULT '',
  team         text NOT NULL DEFAULT '',
  page         text NOT NULL DEFAULT '',
  conversation text NOT NULL DEFAULT '',
  project      text NOT NULL DEFAULT '',
  version      text NOT NULL DEFAULT '',
  browser      text NOT NULL DEFAULT '',
  detail       text NOT NULL DEFAULT '',
  client_time  timestamptz,
  went_wrong   text NOT NULL,
  goal         text NOT NULL,
  suggestion   text NOT NULL DEFAULT '',
  status       text NOT NULL DEFAULT 'new' CHECK (status IN ('new', 'seen', 'done')),
  status_by    text NOT NULL DEFAULT '',
  images       jsonb NOT NULL DEFAULT '[]',
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (email, key)
);

CREATE INDEX feedback_items_newest ON feedback_items (id DESC);
CREATE INDEX feedback_items_status ON feedback_items (status, id DESC);
CREATE INDEX feedback_items_sender ON feedback_items (email, created_at DESC);

-- Pictures kept in the database itself (no R2 bucket configured when they were sent). Named by their sha256, so the
-- same picture sent twice is one row; with a bucket they are the object feedback/<sha256> instead and not here.
CREATE TABLE feedback_pictures (
  sha256     text PRIMARY KEY,
  data       bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
