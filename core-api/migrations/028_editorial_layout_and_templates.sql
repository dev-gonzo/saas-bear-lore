CREATE TABLE IF NOT EXISTS platform.manuscript_layout_settings (
  manuscript_id uuid PRIMARY KEY REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  workspace_id uuid NOT NULL,
  default_layout jsonb NOT NULL DEFAULT '{}'::jsonb,
  chapter_opening jsonb NOT NULL DEFAULT '{}'::jsonb,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS manuscript_layout_settings_ws ON platform.manuscript_layout_settings(workspace_id);

REVOKE ALL ON platform.manuscript_layout_settings FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.manuscript_layout_settings TO bear_lore_runtime;

CREATE TABLE IF NOT EXISTS platform.editorial_templates (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  work_id uuid NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  name text NOT NULL,
  category text NOT NULL DEFAULT 'custom',
  layout jsonb NOT NULL DEFAULT '{}'::jsonb,
  default_alignment text NOT NULL DEFAULT 'justify',
  is_system boolean NOT NULL DEFAULT false,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS editorial_templates_ws ON platform.editorial_templates(workspace_id, work_id);

REVOKE ALL ON platform.editorial_templates FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.editorial_templates TO bear_lore_runtime;

ALTER TABLE platform.manuscript_sections
  ADD COLUMN IF NOT EXISTS chapter_opening jsonb NULL;
