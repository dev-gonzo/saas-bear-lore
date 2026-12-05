ALTER TABLE platform.workspaces
  ADD COLUMN IF NOT EXISTS storage_quota_bytes bigint NOT NULL DEFAULT 104857600;

ALTER TABLE platform.artifacts
  ADD COLUMN IF NOT EXISTS purged_at timestamptz NULL;

ALTER TABLE platform.artifact_versions
  ADD COLUMN IF NOT EXISTS reservation_expires_at timestamptz NULL,
  ADD COLUMN IF NOT EXISTS purged_at timestamptz NULL;

CREATE TABLE IF NOT EXISTS platform.manuscripts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL UNIQUE REFERENCES platform.works(id) ON DELETE CASCADE,
  content_json jsonb NOT NULL DEFAULT '{"type":"doc","content":[]}'::jsonb,
  version integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.manuscript_sections (
  id uuid PRIMARY KEY,
  manuscript_id uuid NOT NULL REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  parent_id uuid NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  section_type text NOT NULL CHECK (section_type IN ('PART', 'CHAPTER', 'SCENE')),
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  position integer NOT NULL CHECK (position >= 0),
  content_json jsonb NOT NULL DEFAULT '{"type":"doc","content":[]}'::jsonb,
  version integer NOT NULL DEFAULT 1,
  archived_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS manuscript_sections_outline ON platform.manuscript_sections(manuscript_id, position) WHERE archived_at IS NULL;

REVOKE ALL ON platform.manuscripts FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.manuscripts TO bear_lore_runtime;
REVOKE ALL ON platform.manuscript_sections FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.manuscript_sections TO bear_lore_runtime;
