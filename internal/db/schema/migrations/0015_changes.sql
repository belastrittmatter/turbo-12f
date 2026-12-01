-- changes: a revision counter per scope that every page reads instead of the data, so a poll whose data has not changed
-- costs one tiny query (see internal/ui/conditional.go). Postgres triggers keep it current: no write path can forget.
--
-- A scope is a conversation ("c:<request id>", found in the stream, scope, key or owner the row carries), "convs" (any
-- conversation changed), "access" (accounts, teams, who may see what), "approvals", "u:<email>" (one person's own
-- documents and connections), or "global" (everything else that is not written on every read). Leases are left out
-- (renewals are heartbeats), as are sessions, tokens, blobs and the outbox.
--
-- Statement-level triggers bump each scope once per statement, in sorted order, so two writers that touch the same scopes
-- in one statement cannot take the row locks in opposite orders.

CREATE TABLE changes (
    scope text PRIMARY KEY,
    rev   bigint NOT NULL
);

CREATE FUNCTION change_scope(s text) RETURNS text LANGUAGE sql IMMUTABLE AS $f$
    SELECT CASE
        WHEN s ~ 'r-[0-9]{8}-[0-9]{6}-[0-9a-f]{4}' THEN 'c:' || substring(s FROM 'r-[0-9]{8}-[0-9]{6}-[0-9a-f]{4}')
        WHEN s = 'access' THEN 'access'
        ELSE 'global'
    END
$f$;

CREATE FUNCTION changes_bump(scopes text[]) RETURNS void LANGUAGE sql SET search_path FROM CURRENT AS $f$
    INSERT INTO changes (scope, rev)
    SELECT d.s, 1 FROM (
        SELECT DISTINCT u.s
        FROM unnest(CASE WHEN EXISTS (SELECT 1 FROM unnest(scopes) AS x(s) WHERE x.s LIKE 'c:%') THEN scopes || ARRAY['convs'] ELSE scopes END) AS u(s)
        WHERE u.s IS NOT NULL
        ORDER BY u.s
    ) d
    ON CONFLICT (scope) DO UPDATE SET rev = changes.rev + 1
$f$;

DECLARE
    t record;
BEGIN
    FOR t IN
        SELECT * FROM (VALUES
            ('events',               'ARRAY[change_scope(r.stream)]', true),
            ('log_entries',          'ARRAY[change_scope(r.stream)]', true),
            ('documents',            'ARRAY[CASE WHEN r.key LIKE ''%@%'' THEN ''u:'' || r.key ELSE change_scope(r.key) END]', true),
            ('conversations',        'ARRAY[change_scope(r.request_id)]', false),
            ('files',                'ARRAY[change_scope(r.scope)]', true),
            ('runs',                 'ARRAY[change_scope(r.id)]', true),
            ('lanes',                'ARRAY[change_scope(r.owner)]', true),
            ('decisions',            'ARRAY[change_scope(r.scope)]', true),
            ('role_reports',         'ARRAY[change_scope(r.request_id)]', true),
            ('approvals',            'ARRAY[change_scope(r.request_id), ''approvals'']', true),
            ('cloud_jobs',           'ARRAY[change_scope(r.request_id), change_scope(r.key)]', true),
            ('cloud_tasks',          'ARRAY[''global'']', true),
            ('projects',             'ARRAY[''global'']', true),
            ('project_snapshots',    'ARRAY[''global'']', true),
            ('project_env_vars',     'ARRAY[''global'']', true),
            ('agent_spans',          'ARRAY[change_scope(r.conversation_id)]', true),
            ('human_waits',          'ARRAY[change_scope(r.conversation_id)]', true),
            ('sloppiness_samples',   'ARRAY[change_scope(r.conversation_id)]', true),
            ('users',                'ARRAY[''access'']', true),
            ('team_members',         'ARRAY[''access'']', true),
            ('workspaces',           'ARRAY[''access'']', true),
            ('workspace_members',    'ARRAY[''access'']', true),
            ('workspace_projects',   'ARRAY[''access'']', true),
            ('testers',              'ARRAY[''access'']', true),
            ('team_access_requests', 'ARRAY[''access'']', true),
            ('access_head',          'ARRAY[''access'']', true),
            ('user_connections',     'ARRAY[''u:'' || r.email]', true)
        ) AS v(tbl, expr, on_update)
    LOOP
        -- One function serves the insert and delete triggers (their transition table is called "changed").
        EXECUTE format($fn$
            CREATE FUNCTION %1$I() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $body$
            BEGIN
                PERFORM changes_bump(ARRAY(SELECT unnest(%2$s) FROM changed r));
                RETURN NULL;
            END
            $body$
        $fn$, 'changes_' || t.tbl, t.expr);
        EXECUTE format('CREATE TRIGGER changes_ins AFTER INSERT ON %I REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION %I()',
            t.tbl, 'changes_' || t.tbl);
        EXECUTE format('CREATE TRIGGER changes_del AFTER DELETE ON %I REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION %I()',
            t.tbl, 'changes_' || t.tbl);
        IF t.on_update THEN
            -- An update can move a row between scopes, so both its old and its new version count.
            EXECUTE format($fn$
                CREATE FUNCTION %1$I() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $body$
                BEGIN
                    PERFORM changes_bump(ARRAY(SELECT unnest(%2$s) FROM (SELECT * FROM changed UNION ALL SELECT * FROM old_rows) r));
                    RETURN NULL;
                END
                $body$
            $fn$, 'changes_' || t.tbl || '_upd', t.expr);
            EXECUTE format('CREATE TRIGGER changes_upd AFTER UPDATE ON %I REFERENCING OLD TABLE AS old_rows NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION %I()',
                t.tbl, 'changes_' || t.tbl || '_upd');
        END IF;
    END LOOP;
END;

-- Every event appended also updates conversations.last_seq; that is already counted through the event itself, so only
-- an update that changes what a person set (title, pin, archive, project) counts here.
CREATE FUNCTION changes_conversation() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $f$
BEGIN
    PERFORM changes_bump(ARRAY[change_scope(NEW.request_id)]);
    RETURN NULL;
END
$f$;
CREATE TRIGGER changes_upd AFTER UPDATE ON conversations FOR EACH ROW
    WHEN ((OLD.project, OLD.team, OLD.created_by, OLD.title, OLD.pinned, OLD.archived, OLD.phase, OLD.doc)
          IS DISTINCT FROM (NEW.project, NEW.team, NEW.created_by, NEW.title, NEW.pinned, NEW.archived, NEW.phase, NEW.doc))
    EXECUTE FUNCTION changes_conversation();

-- A lock taken or dropped on a conversation changes whether it is busy. A renewal of a live lease does not: it runs
-- every few seconds for as long as a job does.
CREATE FUNCTION changes_lease() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $f$
DECLARE
    s text := change_scope(coalesce(NEW.name, OLD.name));
BEGIN
    IF s LIKE 'c:%' THEN
        PERFORM changes_bump(ARRAY[s]);
    END IF;
    RETURN NULL;
END
$f$;
CREATE TRIGGER changes_ins AFTER INSERT ON leases FOR EACH ROW EXECUTE FUNCTION changes_lease();
CREATE TRIGGER changes_del AFTER DELETE ON leases FOR EACH ROW EXECUTE FUNCTION changes_lease();
CREATE TRIGGER changes_upd AFTER UPDATE ON leases FOR EACH ROW
    WHEN (OLD.owner IS DISTINCT FROM NEW.owner OR OLD.expires_at <= now())
    EXECUTE FUNCTION changes_lease();
