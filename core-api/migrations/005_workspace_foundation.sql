CREATE TABLE IF NOT EXISTS platform.workspaces (
  id uuid PRIMARY KEY REFERENCES platform.tenants(id) ON DELETE RESTRICT,
  name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
  owner_subject text NOT NULL CHECK (owner_subject <> ''),
  kind text NOT NULL DEFAULT 'personal' CHECK (kind IN ('personal')),
  version integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS workspaces_one_personal_per_owner
  ON platform.workspaces(owner_subject) WHERE kind = 'personal';

CREATE TABLE IF NOT EXISTS platform.workspace_memberships (
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  subject text NOT NULL CHECK (subject <> ''),
  role text NOT NULL CHECK (role = 'OWNER'),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, subject)
);

CREATE OR REPLACE FUNCTION platform.create_personal_workspace(
  p_id uuid, p_slug text, p_name text, p_subject text
) RETURNS TABLE(id uuid, created boolean)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = platform, pg_temp AS $$
DECLARE existing_id uuid;
BEGIN
  SELECT w.id INTO existing_id FROM workspaces w WHERE w.owner_subject = p_subject AND w.kind = 'personal';
  IF FOUND THEN RETURN QUERY SELECT existing_id, false; RETURN; END IF;
  INSERT INTO tenants (id, slug) VALUES (p_id, p_slug);
  INSERT INTO workspaces (id, name, owner_subject) VALUES (p_id, p_name, p_subject);
  INSERT INTO workspace_memberships (workspace_id, subject, role) VALUES (p_id, p_subject, 'OWNER');
  RETURN QUERY SELECT p_id, true;
EXCEPTION WHEN unique_violation THEN
  SELECT w.id INTO existing_id FROM workspaces w WHERE w.owner_subject = p_subject AND w.kind = 'personal';
  IF FOUND THEN RETURN QUERY SELECT existing_id, false; ELSE RAISE; END IF;
END;
$$;

REVOKE ALL ON FUNCTION platform.create_personal_workspace(uuid, text, text, text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION platform.create_personal_workspace(uuid, text, text, text) TO bear_lore_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.workspaces, platform.workspace_memberships TO bear_lore_runtime;
