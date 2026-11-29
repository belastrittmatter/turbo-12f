-- Infrastructure every store builds on: leases, the hash-chained event log, content-addressed blobs and the
-- files that point at them, small CAS documents, plain append-only logs, and the outbox.

-- leases: DB-held locks with a TTL (replace every *.lock file). Time is the database clock.
CREATE TABLE leases (
    name        text PRIMARY KEY,
    owner       text NOT NULL,
    generation  bigint NOT NULL DEFAULT 1,
    acquired_at timestamptz NOT NULL DEFAULT now(),
    renewed_at  timestamptz NOT NULL DEFAULT now(),
    expires_at  timestamptz NOT NULL
);
CREATE INDEX leases_expires_idx ON leases (expires_at);

-- events: append-only, hash-chained logs, one stream per request ("request:<id>") or run ("run:<id>").
-- line holds the exact bytes of the JSON line as the owner wrote it (no trailing newline), so the owner's
-- chain verification runs over those bytes unchanged. doc is the same line as jsonb, for SQL only.
CREATE TABLE events (
    stream     text NOT NULL,
    seq        bigint NOT NULL CHECK (seq >= 1),
    prev_hash  text NOT NULL,
    hash       text NOT NULL,
    line       bytea NOT NULL,
    doc        jsonb NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (stream, seq)
);
CREATE INDEX events_type_idx ON events ((doc ->> 'type'), created_at);

CREATE FUNCTION events_append_only() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
    IF TG_OP = 'DELETE' AND current_setting('t12.purge', true) = 'on' THEN
        RETURN OLD;
    END IF;
    RAISE EXCEPTION 'events is append-only' USING ERRCODE = '23000';
END
$f$;
CREATE TRIGGER events_no_update_delete BEFORE UPDATE OR DELETE ON events
    FOR EACH ROW EXECUTE FUNCTION events_append_only();
CREATE TRIGGER events_no_truncate BEFORE TRUNCATE ON events
    FOR EACH STATEMENT EXECUTE FUNCTION events_append_only();

-- blobs: content-addressed evidence. A row in blobs exists only once every chunk is in blob_chunks.
CREATE TABLE blobs (
    sha256     text PRIMARY KEY,
    size       bigint NOT NULL CHECK (size >= 0),
    chunks     int NOT NULL CHECK (chunks >= 0),
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE blob_chunks (
    sha256     text NOT NULL,
    idx        int NOT NULL CHECK (idx >= 0),
    data       bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (sha256, idx)
);

-- files: a named file inside a scope ("request:<id>", "run:<id>", "job:<key>", "context:<id>") that points at a blob.
-- This replaces the folders under the state home; path is relative to the scope and uses '/'.
CREATE TABLE files (
    scope      text NOT NULL,
    path       text NOT NULL,
    sha256     text NOT NULL REFERENCES blobs (sha256),
    bytes      bigint NOT NULL CHECK (bytes >= 0),
    rev        bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (scope, path)
);
CREATE INDEX files_sha_idx ON files (sha256);

-- documents: small mutable JSON documents with optimistic concurrency (rev), replacing SaveJSON/LoadJSON and
-- the lock around its read-modify-write. kind names the store, key the instance ('' for a singleton).
CREATE TABLE documents (
    kind       text NOT NULL,
    key        text NOT NULL DEFAULT '',
    doc        jsonb NOT NULL,
    rev        bigint NOT NULL DEFAULT 1,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (kind, key)
);

-- log_entries: plain append-only JSON-lines logs (not hash-chained), ordered by id within a stream.
CREATE TABLE log_entries (
    id         bigserial PRIMARY KEY,
    stream     text NOT NULL,
    at         timestamptz NOT NULL DEFAULT now(),
    line       jsonb NOT NULL
);
CREATE INDEX log_entries_stream_idx ON log_entries (stream, id);

-- outbox: work to deliver later (FactoryBench reports, mail), claimed with a lease-like lock.
CREATE TABLE outbox (
    id         bigserial PRIMARY KEY,
    topic      text NOT NULL,
    dedupe_key text,
    payload    jsonb NOT NULL,
    attempts   int NOT NULL DEFAULT 0,
    run_after  timestamptz NOT NULL DEFAULT now(),
    locked_by  text,
    locked_until timestamptz,
    done_at    timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX outbox_dedupe_idx ON outbox (topic, dedupe_key) WHERE dedupe_key IS NOT NULL;
CREATE INDEX outbox_ready_idx ON outbox (topic, run_after) WHERE done_at IS NULL;
