CREATE TABLE IF NOT EXISTS platform.catalogs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  scope_type text NOT NULL CHECK (scope_type IN ('WORKSPACE', 'UNIVERSE', 'WORK')),
  scope_id uuid NOT NULL,
  slug text NOT NULL CHECK (char_length(btrim(slug)) BETWEEN 1 AND 80),
  name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 2000),
  is_system boolean NOT NULL DEFAULT false,
  version integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS catalogs_unique_slug ON platform.catalogs(workspace_id, scope_type, scope_id, slug);
CREATE UNIQUE INDEX IF NOT EXISTS catalogs_unique_name ON platform.catalogs(workspace_id, scope_type, scope_id, lower(name));

CREATE TABLE IF NOT EXISTS platform.catalog_fields (
  id uuid PRIMARY KEY,
  catalog_id uuid NOT NULL REFERENCES platform.catalogs(id) ON DELETE CASCADE,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  field_key text NOT NULL CHECK (char_length(btrim(field_key)) BETWEEN 1 AND 64),
  label text NOT NULL CHECK (char_length(btrim(label)) BETWEEN 1 AND 120),
  field_type text NOT NULL CHECK (field_type IN ('TEXT', 'NUMBER', 'BOOLEAN', 'DATE', 'ENUM')),
  required boolean NOT NULL DEFAULT false,
  options_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (catalog_id, field_key)
);

CREATE TABLE IF NOT EXISTS platform.entities (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  catalog_id uuid NOT NULL REFERENCES platform.catalogs(id) ON DELETE CASCADE,
  scope_type text NOT NULL CHECK (scope_type IN ('WORKSPACE', 'UNIVERSE', 'WORK')),
  scope_id uuid NOT NULL,
  name text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 200),
  summary text NOT NULL DEFAULT '' CHECK (char_length(summary) <= 4000),
  version integer NOT NULL DEFAULT 1,
  archived_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS entities_active_by_workspace ON platform.entities(workspace_id, catalog_id, created_at DESC) WHERE archived_at IS NULL;

CREATE TABLE IF NOT EXISTS platform.entity_history (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  old_name text NOT NULL,
  new_name text NOT NULL,
  old_summary text NOT NULL,
  new_summary text NOT NULL,
  changed_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.entity_facts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  field_id uuid NOT NULL REFERENCES platform.catalog_fields(id) ON DELETE CASCADE,
  field_key text NOT NULL,
  value_json jsonb NOT NULL,
  certainty text NOT NULL DEFAULT 'CONFIRMED',
  version integer NOT NULL DEFAULT 1,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.entity_fact_history (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  fact_id uuid NOT NULL REFERENCES platform.entity_facts(id) ON DELETE CASCADE,
  old_value_json jsonb NOT NULL,
  new_value_json jsonb NOT NULL,
  reason text NOT NULL DEFAULT '',
  corrected_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.entity_aliases (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  alias_text text NOT NULL CHECK (char_length(btrim(alias_text)) BETWEEN 1 AND 200),
  context_note text NOT NULL DEFAULT '' CHECK (char_length(context_note) <= 200),
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS entity_aliases_search ON platform.entity_aliases(workspace_id, lower(alias_text));

CREATE TABLE IF NOT EXISTS platform.entity_mentions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  manuscript_id uuid NOT NULL REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  revision_number integer NOT NULL CHECK (revision_number >= 1),
  anchor_from integer NOT NULL CHECK (anchor_from >= 0),
  anchor_to integer NOT NULL CHECK (anchor_to >= anchor_from),
  surface_text text NOT NULL DEFAULT '',
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.entity_mention_history (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  mention_id uuid NOT NULL REFERENCES platform.entity_mentions(id) ON DELETE CASCADE,
  old_entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  new_entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  corrected_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.catalogs, platform.catalog_fields, platform.entities, platform.entity_history, platform.entity_facts, platform.entity_fact_history, platform.entity_aliases, platform.entity_mentions, platform.entity_mention_history FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.catalogs, platform.catalog_fields, platform.entities, platform.entity_history, platform.entity_facts, platform.entity_fact_history, platform.entity_aliases, platform.entity_mentions, platform.entity_mention_history TO bear_lore_runtime;
