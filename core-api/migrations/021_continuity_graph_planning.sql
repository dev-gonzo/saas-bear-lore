CREATE TABLE IF NOT EXISTS platform.continuity_alerts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  alert_type text NOT NULL,
  description text NOT NULL,
  source_a_ref text NOT NULL,
  source_b_ref text NOT NULL,
  evidence_json jsonb NOT NULL DEFAULT '{}'::jsonb,
  status text NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'RESOLVED', 'DISMISSED')),
  resolution_note text NOT NULL DEFAULT '',
  resolved_by text NULL,
  resolved_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.narrative_plans (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NULL REFERENCES platform.works(id) ON DELETE SET NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  description text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.planned_items (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  plan_id uuid NOT NULL REFERENCES platform.narrative_plans(id) ON DELETE CASCADE,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  description text NOT NULL DEFAULT '',
  status text NOT NULL DEFAULT 'IDEA' CHECK (status IN ('IDEA', 'PLANNED', 'DRAFTING', 'DONE', 'DISCARDED')),
  position integer NOT NULL DEFAULT 0,
  version integer NOT NULL DEFAULT 1,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.planned_item_history (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  item_id uuid NOT NULL REFERENCES platform.planned_items(id) ON DELETE CASCADE,
  old_status text NOT NULL,
  new_status text NOT NULL,
  old_title text NOT NULL,
  new_title text NOT NULL,
  changed_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.mind_maps (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  plan_id uuid NOT NULL REFERENCES platform.narrative_plans(id) ON DELETE CASCADE,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  map_kind text NOT NULL DEFAULT 'MIND_MAP' CHECK (map_kind IN ('MIND_MAP', 'NARRATIVE_FLOW')),
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.mind_map_nodes (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  map_id uuid NOT NULL REFERENCES platform.mind_maps(id) ON DELETE CASCADE,
  label text NOT NULL CHECK (char_length(btrim(label)) BETWEEN 1 AND 200),
  x double precision NOT NULL DEFAULT 0,
  y double precision NOT NULL DEFAULT 0,
  entity_id uuid NULL REFERENCES platform.entities(id) ON DELETE SET NULL,
  planned_item_id uuid NULL REFERENCES platform.planned_items(id) ON DELETE SET NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.mind_map_edges (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  map_id uuid NOT NULL REFERENCES platform.mind_maps(id) ON DELETE CASCADE,
  from_node_id uuid NOT NULL REFERENCES platform.mind_map_nodes(id) ON DELETE CASCADE,
  to_node_id uuid NOT NULL REFERENCES platform.mind_map_nodes(id) ON DELETE CASCADE,
  label text NOT NULL DEFAULT '',
  branch_condition text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.continuity_alerts, platform.narrative_plans, platform.planned_items, platform.planned_item_history, platform.mind_maps, platform.mind_map_nodes, platform.mind_map_edges FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.continuity_alerts, platform.narrative_plans, platform.planned_items, platform.planned_item_history, platform.mind_maps, platform.mind_map_nodes, platform.mind_map_edges TO bear_lore_runtime;
