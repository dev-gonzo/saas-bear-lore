DROP INDEX IF EXISTS platform.workspaces_one_personal_per_owner;

CREATE INDEX IF NOT EXISTS workspaces_by_owner_subject
  ON platform.workspaces(owner_subject, created_at);

CREATE OR REPLACE FUNCTION platform.create_personal_workspace(
  p_id uuid, p_slug text, p_name text, p_subject text
) RETURNS TABLE(id uuid, created boolean)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = platform, pg_temp AS $$
BEGIN
  INSERT INTO tenants (id, slug) VALUES (p_id, p_slug);
  INSERT INTO workspaces (id, name, owner_subject) VALUES (p_id, p_name, p_subject);
  INSERT INTO workspace_memberships (workspace_id, subject, role) VALUES (p_id, p_subject, 'OWNER');
  RETURN QUERY SELECT p_id, true;
END;
$$;

REVOKE ALL ON FUNCTION platform.create_personal_workspace(uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.create_personal_workspace(uuid, text, text, text) TO bear_lore_runtime;
