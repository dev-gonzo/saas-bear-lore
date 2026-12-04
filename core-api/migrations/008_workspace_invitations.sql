CREATE TABLE IF NOT EXISTS platform.workspace_invitations (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  invitee_email text NOT NULL CHECK (char_length(btrim(invitee_email)) BETWEEN 3 AND 320),
  role text NOT NULL CHECK (role IN ('EDITOR', 'REVIEWER', 'VIEWER')),
  token_hash bytea NOT NULL UNIQUE,
  expires_at timestamptz NOT NULL,
  accepted_at timestamptz,
  created_by_subject text NOT NULL CHECK (created_by_subject <> ''),
  created_at timestamptz NOT NULL DEFAULT now(),
  CHECK (expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS workspace_invitations_by_workspace
  ON platform.workspace_invitations(workspace_id, created_at DESC);

REVOKE ALL ON platform.workspace_invitations FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.workspace_invitations TO bear_lore_runtime;
