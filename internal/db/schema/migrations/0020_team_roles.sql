-- One authorization system for teams (internal/access): a person's role in a team is admin, pm, ba, developer or client.
-- It replaces the team roles owner/member/viewer/client and the per-project levels viewer/editor (the factory-wide
-- users.operator flag stays, but grants nothing inside a team). Old values map owner -> admin, member and editor ->
-- developer, viewer -> pm; client stays. Running it again changes nothing: it only rewrites the old words.
DECLARE
    v_rows    int;
    v_changed int := 0;
BEGIN
    ALTER TABLE workspace_members DROP CONSTRAINT IF EXISTS workspace_members_role_check;
    UPDATE workspace_members
    SET role = CASE role WHEN 'owner' THEN 'admin' WHEN 'member' THEN 'developer' WHEN 'viewer' THEN 'pm' ELSE role END
    WHERE role IN ('owner', 'member', 'viewer');
    GET DIAGNOSTICS v_rows = ROW_COUNT;
    v_changed := v_changed + v_rows;
    ALTER TABLE workspace_members
        ADD CONSTRAINT workspace_members_role_check CHECK (role IN ('admin', 'pm', 'ba', 'developer', 'client'));

    ALTER TABLE team_members DROP CONSTRAINT IF EXISTS team_members_level_check;
    UPDATE team_members
    SET level = CASE level WHEN 'editor' THEN 'developer' WHEN 'viewer' THEN 'pm' ELSE level END
    WHERE level IN ('editor', 'viewer');
    GET DIAGNOSTICS v_rows = ROW_COUNT;
    v_changed := v_changed + v_rows;
    ALTER TABLE team_members
        ADD CONSTRAINT team_members_level_check CHECK (level IN ('pm', 'ba', 'developer', 'client'));

    -- Teams written before the members table kept their people in the workspace document.
    UPDATE workspaces w
    SET doc = jsonb_set(w.doc, '{members}', (
        SELECT coalesce(jsonb_object_agg(e.key,
            to_jsonb(CASE e.value #>> '{}' WHEN 'owner' THEN 'admin' WHEN 'member' THEN 'developer' WHEN 'viewer' THEN 'pm'
                                           WHEN 'editor' THEN 'developer' ELSE e.value #>> '{}' END)), '{}'::jsonb)
        FROM jsonb_each(w.doc -> 'members') AS e))
    WHERE jsonb_typeof(w.doc -> 'members') = 'object';
    GET DIAGNOSTICS v_rows = ROW_COUNT;
    v_changed := v_changed + v_rows;

    -- Anyone who read the people before this ran must read them again before writing.
    IF v_changed > 0 THEN
        UPDATE access_head SET rev = rev + 1;
    END IF;
END;
