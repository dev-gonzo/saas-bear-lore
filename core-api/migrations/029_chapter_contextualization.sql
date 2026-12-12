CREATE TABLE IF NOT EXISTS platform.chapter_chunks (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  chunk_index int NOT NULL,
  chapter_title text NOT NULL DEFAULT '',
  content text NOT NULL,
  token_count int NOT NULL DEFAULT 0,
  content_sha256 char(64) NOT NULL,
  summary text NOT NULL DEFAULT '',
  entities_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  events_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  relations_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  search_tsv tsvector GENERATED ALWAYS AS (to_tsvector('portuguese', coalesce(chapter_title, '') || ' ' || coalesce(summary, '') || ' ' || coalesce(content, ''))) STORED,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, section_id, chunk_index)
);

CREATE INDEX IF NOT EXISTS chapter_chunks_work_idx ON platform.chapter_chunks(workspace_id, work_id, section_id, chunk_index);
CREATE INDEX IF NOT EXISTS chapter_chunks_tsv_idx ON platform.chapter_chunks USING gin(search_tsv);

REVOKE ALL ON platform.chapter_chunks FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.chapter_chunks TO bear_lore_runtime;

CREATE TABLE IF NOT EXISTS platform.chapter_contextualizations (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  content_sha256 char(64) NOT NULL,
  status text NOT NULL DEFAULT 'READY',
  summary text NOT NULL DEFAULT '',
  chunk_count int NOT NULL DEFAULT 0,
  entity_count int NOT NULL DEFAULT 0,
  event_count int NOT NULL DEFAULT 0,
  relation_count int NOT NULL DEFAULT 0,
  entities_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  events_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  relations_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, section_id)
);

CREATE INDEX IF NOT EXISTS chapter_contextualizations_work_idx ON platform.chapter_contextualizations(workspace_id, work_id);

REVOKE ALL ON platform.chapter_contextualizations FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.chapter_contextualizations TO bear_lore_runtime;
