ALTER TABLE platform.ai_conversations
  ADD COLUMN IF NOT EXISTS deleted_at timestamptz NULL;

ALTER TABLE platform.curation_items
  ADD COLUMN IF NOT EXISTS stale boolean NOT NULL DEFAULT false;

CREATE TABLE IF NOT EXISTS platform.ai_conversation_messages (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  conversation_id uuid NOT NULL REFERENCES platform.ai_conversations(id) ON DELETE CASCADE,
  role text NOT NULL CHECK (role IN ('USER', 'ASSISTANT')),
  content text NOT NULL,
  citations_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  has_source boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.extraction_jobs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  revision_number integer NOT NULL DEFAULT 1,
  content_sha256 text NOT NULL,
  status text NOT NULL DEFAULT 'COMPLETED' CHECK (status IN ('QUEUED', 'RUNNING', 'COMPLETED', 'FAILED')),
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, section_id, revision_number, content_sha256)
);

CREATE TABLE IF NOT EXISTS platform.extraction_proposals (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  job_id uuid NOT NULL REFERENCES platform.extraction_jobs(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  proposal_kind text NOT NULL,
  payload_json jsonb NOT NULL,
  evidence_excerpt text NOT NULL DEFAULT '',
  certainty text NOT NULL DEFAULT 'POSSIBLE',
  stale boolean NOT NULL DEFAULT false,
  curation_item_id uuid NULL REFERENCES platform.curation_items(id) ON DELETE SET NULL,
  status text NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'QUEUED', 'APPROVED', 'REJECTED')),
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.ai_conversation_messages, platform.extraction_jobs, platform.extraction_proposals FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.ai_conversation_messages, platform.extraction_jobs, platform.extraction_proposals TO bear_lore_runtime;
