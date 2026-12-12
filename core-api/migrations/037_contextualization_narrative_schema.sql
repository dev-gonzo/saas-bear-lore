ALTER TABLE platform.chapter_contextualizations
  ADD COLUMN IF NOT EXISTS structure_json jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE platform.narrative_events
  ADD COLUMN IF NOT EXISTS nature text NOT NULL DEFAULT 'fato'
  CHECK (nature IN ('fato','sonho','visao','lembranca','hipotese','indefinido'));

CREATE UNIQUE INDEX IF NOT EXISTS works_workspace_id_id_unique
  ON platform.works (workspace_id, id);

CREATE TABLE IF NOT EXISTS platform.work_contextualization_consolidations (
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  entities_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  events_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  relations_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  source_hash text NOT NULL DEFAULT '',
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (workspace_id, work_id),
  FOREIGN KEY (workspace_id, work_id) REFERENCES platform.works(workspace_id, id) ON DELETE CASCADE
);

REVOKE ALL ON platform.work_contextualization_consolidations FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.work_contextualization_consolidations TO bear_lore_runtime;
