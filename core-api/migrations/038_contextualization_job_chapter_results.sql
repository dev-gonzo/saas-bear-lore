CREATE TABLE IF NOT EXISTS platform.contextualization_job_chapter_results (
  job_id uuid NOT NULL REFERENCES platform.contextualization_jobs(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  content_sha256 char(64) NOT NULL,
  outcome text NOT NULL CHECK (outcome IN ('UPDATED', 'SKIPPED')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (job_id, section_id)
);

CREATE INDEX IF NOT EXISTS contextualization_job_chapter_results_workspace_idx
  ON platform.contextualization_job_chapter_results (job_id, outcome);

REVOKE ALL ON platform.contextualization_job_chapter_results FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.contextualization_job_chapter_results TO bear_lore_runtime;
