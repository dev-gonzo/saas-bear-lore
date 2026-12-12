CREATE TABLE IF NOT EXISTS platform.contextualization_jobs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  requested_by text NOT NULL,
  force boolean NOT NULL DEFAULT false,
  status text NOT NULL CHECK (status IN ('QUEUED', 'RUNNING', 'COMPLETED', 'FAILED', 'CANCELLED')),
  total_chapters integer NOT NULL DEFAULT 0,
  processed_chapters integer NOT NULL DEFAULT 0,
  updated_chapters integer NOT NULL DEFAULT 0,
  skipped_chapters integer NOT NULL DEFAULT 0,
  current_chapter_title text NOT NULL DEFAULT '',
  error_message text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS contextualization_jobs_work_idx
  ON platform.contextualization_jobs (workspace_id, work_id, created_at DESC);

REVOKE ALL ON TABLE platform.contextualization_jobs FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE platform.contextualization_jobs TO bear_lore_runtime;
