CREATE TABLE IF NOT EXISTS platform.work_import_drafts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  artifact_id uuid NULL,
  proposed_title text NOT NULL CHECK (char_length(btrim(proposed_title)) BETWEEN 1 AND 200),
  blocks_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  chapters_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  warnings_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  version integer NOT NULL DEFAULT 1,
  status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'COMMITTED')),
  committed_work_id uuid NULL REFERENCES platform.works(id) ON DELETE SET NULL,
  idempotency_key text NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, idempotency_key)
);

REVOKE ALL ON platform.work_import_drafts FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.work_import_drafts TO bear_lore_runtime;
