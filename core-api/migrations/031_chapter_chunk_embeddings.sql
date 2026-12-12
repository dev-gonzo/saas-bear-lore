CREATE TABLE IF NOT EXISTS platform.chapter_chunk_embeddings (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  chunk_index integer NOT NULL,
  model_name text NOT NULL,
  dimensions integer NOT NULL CHECK (dimensions = 768),
  content_sha256 char(64) NOT NULL,
  embedding vector(768) NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, section_id, chunk_index, model_name, content_sha256),
  FOREIGN KEY (workspace_id, section_id, chunk_index)
    REFERENCES platform.chapter_chunks(workspace_id, section_id, chunk_index) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS chapter_chunk_embeddings_scope_idx
  ON platform.chapter_chunk_embeddings (workspace_id, work_id, model_name, section_id, chunk_index);
CREATE INDEX IF NOT EXISTS chapter_chunk_embeddings_hnsw_idx
  ON platform.chapter_chunk_embeddings USING hnsw (embedding vector_cosine_ops);

REVOKE ALL ON platform.chapter_chunk_embeddings FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.chapter_chunk_embeddings TO bear_lore_runtime;
