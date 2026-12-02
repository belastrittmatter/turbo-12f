-- Third-party services a project connects to (internal/integrations), recorded when a spec that names them is
-- confirmed: one row per provider, so a later change replaces the earlier description. doc is the integration as the
-- spec holds it (provider, use, auth, env_vars, callback_path); the values of its env vars live in project_env_vars and
-- are never copied here. request is the conversation whose spec declared it, which is where a missing key is shown.
CREATE TABLE project_integrations (
    project    text NOT NULL,
    provider   text NOT NULL,
    request    text NOT NULL DEFAULT '',
    doc        jsonb NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (project, provider)
);
CREATE INDEX project_integrations_request_idx ON project_integrations (request) WHERE request <> '';

CREATE FUNCTION changes_project_integrations() RETURNS trigger LANGUAGE plpgsql SET search_path FROM CURRENT AS $f$
BEGIN
    PERFORM changes_bump(ARRAY['global']);
    RETURN NULL;
END
$f$;
CREATE TRIGGER changes_ins AFTER INSERT ON project_integrations REFERENCING NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION changes_project_integrations();
CREATE TRIGGER changes_del AFTER DELETE ON project_integrations REFERENCING OLD TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION changes_project_integrations();
CREATE TRIGGER changes_upd AFTER UPDATE ON project_integrations REFERENCING OLD TABLE AS old_rows NEW TABLE AS changed FOR EACH STATEMENT EXECUTE FUNCTION changes_project_integrations();
