CREATE TABLE IF NOT EXISTS platform.universes (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 4000),
  version integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS universes_by_workspace ON platform.universes(workspace_id, created_at DESC);
REVOKE ALL ON platform.universes FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.universes TO bear_lore_runtime;
