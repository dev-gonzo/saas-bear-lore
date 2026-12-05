ALTER TABLE platform.manuscript_sections
  ADD COLUMN IF NOT EXISTS plain_text text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS word_count integer NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS current_revision_number integer NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS platform.manuscript_revisions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  manuscript_id uuid NOT NULL REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  revision_number integer NOT NULL CHECK (revision_number >= 1),
  content_json jsonb NOT NULL,
  plain_text text NOT NULL,
  content_hash text NOT NULL,
  word_count integer NOT NULL DEFAULT 0,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (section_id, revision_number)
);

CREATE TABLE IF NOT EXISTS platform.manuscript_snapshots (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  manuscript_id uuid NOT NULL REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  label text NOT NULL CHECK (char_length(btrim(label)) BETWEEN 1 AND 120),
  sections_json jsonb NOT NULL,
  plain_text text NOT NULL,
  word_count integer NOT NULL DEFAULT 0,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.manuscript_comments (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  manuscript_id uuid NOT NULL REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  revision_number integer NOT NULL,
  anchor_from integer NOT NULL CHECK (anchor_from >= 0),
  anchor_to integer NOT NULL CHECK (anchor_to >= anchor_from),
  body text NOT NULL CHECK (char_length(btrim(body)) BETWEEN 1 AND 2000),
  status text NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'RESOLVED')),
  created_by text NOT NULL,
  resolved_by text NULL,
  resolved_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.manuscript_revisions FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.manuscript_revisions TO bear_lore_runtime;
REVOKE ALL ON platform.manuscript_snapshots FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.manuscript_snapshots TO bear_lore_runtime;
REVOKE ALL ON platform.manuscript_comments FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.manuscript_comments TO bear_lore_runtime;
