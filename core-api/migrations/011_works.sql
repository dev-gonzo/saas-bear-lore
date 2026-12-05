CREATE TABLE IF NOT EXISTS platform.works (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  universe_id uuid NULL REFERENCES platform.universes(id) ON DELETE SET NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  synopsis text NOT NULL DEFAULT '' CHECK (char_length(synopsis) <= 8000),
  genre text NOT NULL DEFAULT '' CHECK (char_length(genre) <= 120),
  language text NOT NULL DEFAULT 'pt-BR' CHECK (char_length(btrim(language)) BETWEEN 2 AND 20),
  restricted boolean NOT NULL DEFAULT false,
  version integer NOT NULL DEFAULT 1,
  archived_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS works_active_by_workspace ON platform.works(workspace_id, created_at DESC) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS works_by_universe ON platform.works(workspace_id, universe_id) WHERE universe_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS platform.work_permissions (
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  subject text NOT NULL,
  access_level text NOT NULL CHECK (access_level IN ('READ', 'WRITE', 'ADMIN')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (work_id, subject)
);

REVOKE ALL ON platform.works FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.works TO bear_lore_runtime;
REVOKE ALL ON platform.work_permissions FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.work_permissions TO bear_lore_runtime;
