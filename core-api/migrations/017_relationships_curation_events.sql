CREATE TABLE IF NOT EXISTS platform.relationship_types (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  code text NOT NULL CHECK (char_length(btrim(code)) BETWEEN 1 AND 64),
  label text NOT NULL CHECK (char_length(btrim(label)) BETWEEN 1 AND 120),
  directional boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, code)
);

CREATE TABLE IF NOT EXISTS platform.relationships (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  type_id uuid NOT NULL REFERENCES platform.relationship_types(id) ON DELETE CASCADE,
  from_entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  to_entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  note text NOT NULL DEFAULT '',
  version integer NOT NULL DEFAULT 1,
  revoked_at timestamptz NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.evidences (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  target_type text NOT NULL CHECK (target_type IN ('FACT', 'RELATIONSHIP', 'MENTION', 'EVENT')),
  target_id uuid NOT NULL,
  source_type text NOT NULL CHECK (source_type IN ('SCENE', 'ARTIFACT', 'EXTERNAL')),
  source_id text NOT NULL,
  excerpt text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.curation_items (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  item_type text NOT NULL,
  original_payload_json jsonb NOT NULL,
  proposed_payload_json jsonb NOT NULL,
  has_conflict boolean NOT NULL DEFAULT false,
  status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'REJECTED')),
  reviewed_by text NULL,
  reviewed_at timestamptz NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.entity_merges (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  source_entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  target_entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  target_version_at_merge integer NOT NULL,
  moved_alias_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
  moved_mention_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
  undone_at timestamptz NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.resolution_rules (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  scope_type text NOT NULL CHECK (scope_type IN ('WORKSPACE', 'UNIVERSE', 'WORK')),
  scope_id uuid NOT NULL,
  alias_text text NOT NULL CHECK (char_length(btrim(alias_text)) BETWEEN 1 AND 200),
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS resolution_rules_unique_scope_alias ON platform.resolution_rules (workspace_id, scope_type, scope_id, lower(alias_text));

CREATE TABLE IF NOT EXISTS platform.narrative_events (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NULL REFERENCES platform.works(id) ON DELETE SET NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  category text NOT NULL CHECK (char_length(btrim(category)) BETWEEN 1 AND 80),
  description text NOT NULL DEFAULT '',
  certainty text NOT NULL DEFAULT 'CONFIRMED' CHECK (certainty IN ('CONFIRMED', 'PROBABLE', 'POSSIBLE', 'ALLEGED', 'SUSPECTED', 'INDETERMINATE', 'REFUTED')),
  approval_status text NOT NULL DEFAULT 'PENDING' CHECK (approval_status IN ('PENDING', 'APPROVED', 'REJECTED')),
  is_inferred boolean NOT NULL DEFAULT false,
  source_event_id uuid NULL REFERENCES platform.narrative_events(id) ON DELETE SET NULL,
  section_id uuid NULL REFERENCES platform.manuscript_sections(id) ON DELETE SET NULL,
  narrative_position integer NULL,
  chronological_date text NULL,
  chronology_unknown boolean NOT NULL DEFAULT true,
  version integer NOT NULL DEFAULT 1,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.narrative_event_perspectives (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  event_id uuid NOT NULL REFERENCES platform.narrative_events(id) ON DELETE CASCADE,
  observer_type text NOT NULL CHECK (observer_type IN ('CHARACTER', 'READER', 'AUTHOR')),
  observer_entity_id uuid NULL REFERENCES platform.entities(id) ON DELETE SET NULL,
  believed_certainty text NOT NULL CHECK (believed_certainty IN ('CONFIRMED', 'PROBABLE', 'POSSIBLE', 'ALLEGED', 'SUSPECTED', 'INDETERMINATE', 'REFUTED')),
  note text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.relationship_types, platform.relationships, platform.evidences, platform.curation_items, platform.entity_merges, platform.resolution_rules, platform.narrative_events, platform.narrative_event_perspectives FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.relationship_types, platform.relationships, platform.evidences, platform.curation_items, platform.entity_merges, platform.resolution_rules, platform.narrative_events, platform.narrative_event_perspectives TO bear_lore_runtime;
