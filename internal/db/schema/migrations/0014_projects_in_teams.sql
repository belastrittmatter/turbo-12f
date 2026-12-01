-- Teams (internal/access): a project always belongs to a team. An Operator who started a project was left without one
-- (ClaimProject skipped Operators), so those projects sat in no team. Each project in no team moves into the team its
-- creator (projects.connected_by) builds in: their earliest team as owner or member, else a personal team made for
-- them like ClaimProject makes it. A project whose creator is unknown, or has no account, is left as it is.
-- Only projects in no team are touched, so running it again changes nothing.
DECLARE
    v_project record;
    v_team    text;
    v_name    text;
    v_base    text;
    v_suffix  text;
    v_n       int;
    v_moved   int := 0;
BEGIN
    FOR v_project IN
        SELECT pr.name AS project, u.email AS email, u.handle AS handle
        FROM projects pr
        JOIN users u ON u.email = lower(btrim(pr.connected_by))
        WHERE NOT EXISTS (SELECT 1 FROM workspace_projects wp WHERE wp.project = pr.name)
        ORDER BY pr.connected_at, pr.name
    LOOP
        SELECT m.slug INTO v_team
        FROM workspace_members m
        JOIN workspaces w ON w.name = m.slug
        WHERE m.email = v_project.email AND m.role IN ('owner', 'member')
        ORDER BY coalesce((w.doc ->> 'created')::float8, 0), m.slug
        LIMIT 1;

        IF v_team IS NULL THEN
            v_name := left(coalesce(nullif(v_project.handle, ''), split_part(v_project.email, '@', 1)), 40);
            v_name := CASE WHEN v_name = '' THEN 'My workspace' ELSE v_name || '''s workspace' END;
            v_base := coalesce(nullif(btrim(left(btrim(regexp_replace(lower(v_name), '[^a-z0-9]+', '-', 'g'), '-'), 38), '-'), ''), 'workspace');
            v_team := v_base;
            v_n := 2;
            WHILE EXISTS (SELECT 1 FROM workspaces w WHERE w.name = v_team) LOOP
                v_suffix := '-' || v_n;
                v_team := btrim(left(v_base, 39 - length(v_suffix)), '-') || v_suffix;
                v_n := v_n + 1;
            END LOOP;
            INSERT INTO workspaces (name, doc)
            VALUES (v_team, jsonb_build_object('name', v_name, 'description', '', 'created', extract(epoch FROM now())::float8, 'created_by', v_project.email));
            INSERT INTO workspace_members (slug, email, role) VALUES (v_team, v_project.email, 'owner');
        END IF;

        INSERT INTO workspace_projects (project, slug) VALUES (v_project.project, v_team);
        v_moved := v_moved + 1;
        v_team := NULL;
    END LOOP;

    -- Anyone who read the people and teams before this ran must read them again before writing.
    IF v_moved > 0 THEN
        UPDATE access_head SET rev = rev + 1;
    END IF;
END;
