CREATE TABLE IF NOT EXISTS platform.contextualization_entity_staging (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  job_id uuid NOT NULL REFERENCES platform.contextualization_jobs(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  content_sha256 text NOT NULL,
  candidates_json jsonb NOT NULL,
  status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING','CONFIRMED','REJECTED')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, job_id, section_id)
);

CREATE INDEX IF NOT EXISTS contextualization_entity_staging_pending_idx
  ON platform.contextualization_entity_staging (workspace_id, job_id, status);

REVOKE ALL ON platform.contextualization_entity_staging FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.contextualization_entity_staging TO bear_lore_runtime;

ALTER TABLE platform.narrative_event_participants
  DROP CONSTRAINT IF EXISTS narrative_event_participants_role_check;
ALTER TABLE platform.narrative_event_participants
  ADD CONSTRAINT narrative_event_participants_role_check
  CHECK (role IN ('ACTOR','TARGET','LOCATION','OBJECT','PARTICIPANT'));

ALTER TABLE platform.chapter_chunk_entity_refs
  DROP CONSTRAINT IF EXISTS chapter_chunk_entity_refs_link_role_check;
ALTER TABLE platform.chapter_chunk_entity_refs
  ADD CONSTRAINT chapter_chunk_entity_refs_link_role_check
  CHECK (link_role IN ('MENTION','ACTOR','TARGET','LOCATION','OBJECT','PARTICIPANT'));
