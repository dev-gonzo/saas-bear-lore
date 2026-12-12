CREATE TABLE IF NOT EXISTS platform.work_reference_items (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  item_type text NOT NULL CHECK (item_type IN ('CHARACTER','REAL_PERSON','PLACE','OBJECT','ORGANIZATION','EVENT','OTHER')),
  title text NOT NULL DEFAULT '',
  content_html text NOT NULL DEFAULT '',
  content_text text NOT NULL DEFAULT '',
  linked_entity_id uuid NULL REFERENCES platform.entities(id) ON DELETE SET NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (char_length(title) <= 200),
  CHECK (char_length(content_html) <= 100000),
  CHECK (char_length(content_text) <= 50000)
);

CREATE INDEX IF NOT EXISTS work_reference_items_work_idx
  ON platform.work_reference_items (workspace_id, work_id, created_at, id);

CREATE TABLE IF NOT EXISTS platform.work_chapter_notes (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  title text NOT NULL DEFAULT '',
  content_html text NOT NULL DEFAULT '',
  content_text text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (char_length(title) <= 200),
  CHECK (char_length(content_html) <= 100000),
  CHECK (char_length(content_text) <= 50000)
);

CREATE INDEX IF NOT EXISTS work_chapter_notes_order_idx
  ON platform.work_chapter_notes (workspace_id, work_id, section_id, created_at, id);

REVOKE ALL ON platform.work_reference_items, platform.work_chapter_notes FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.work_reference_items, platform.work_chapter_notes TO bear_lore_runtime;
