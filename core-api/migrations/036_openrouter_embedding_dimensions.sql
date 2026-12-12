-- Retain vectors from both local 768-dim and OpenRouter 4096-dim models.
-- Generic vectors permit exact cosine search; pgvector HNSW cannot index 4096 dimensions.
DROP INDEX IF EXISTS platform.chapter_chunk_embeddings_hnsw_idx;

ALTER TABLE platform.chapter_chunk_embeddings
  DROP CONSTRAINT IF EXISTS chapter_chunk_embeddings_dimensions_check;

ALTER TABLE platform.chapter_chunk_embeddings
  ALTER COLUMN embedding TYPE vector USING embedding::vector;

ALTER TABLE platform.chapter_chunk_embeddings
  ADD CONSTRAINT chapter_chunk_embeddings_dimensions_check
  CHECK (dimensions = vector_dims(embedding));
