-- Hosting accounts a person connects (internal/connections): their own Cloudflare or Vercel account, which the
-- release's production step deploys to. Sealed like the other kinds.
ALTER TABLE user_connections DROP CONSTRAINT user_connections_kind_check;
ALTER TABLE user_connections ADD CONSTRAINT user_connections_kind_check CHECK (kind IN ('github', 'agy', 'omp', 'cloudflare', 'vercel'));

-- Free test sites on the factory's own hosting account (internal/trysite): one row per publish attempt, so the
-- limits (live at once, publishes per project per day) are read from a few rows and a refusal can say when it frees up.
-- state: building (reserved, the build and upload run), live, refused (a limit or a reason said no, nothing was
-- built), failed (the build or upload failed). resource and extra name what must be deleted at the provider when
-- the site expires (a Vercel project or a Worker, and the D1 databases of a Worker); deleted_at is when that was done.
-- The table stays a few rows long: a row is dropped a month after it was deleted or refused.
CREATE TABLE try_sites (
    id           bigserial PRIMARY KEY,
    project      text NOT NULL,
    provider     text NOT NULL DEFAULT '',
    state        text NOT NULL CHECK (state IN ('building', 'live', 'refused', 'failed')),
    url          text NOT NULL DEFAULT '',
    resource     text NOT NULL DEFAULT '',
    extra        text NOT NULL DEFAULT '',
    tree         text NOT NULL DEFAULT '',
    detail       text NOT NULL DEFAULT '',
    request_id   text NOT NULL DEFAULT '',
    requested_by text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz,
    deleted_at   timestamptz
);
CREATE INDEX try_sites_project_idx ON try_sites (project, created_at DESC);
