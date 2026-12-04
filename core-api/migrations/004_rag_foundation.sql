CREATE TABLE IF NOT EXISTS platform.technical_rag_chunks (tenant_id uuid NOT NULL REFERENCES platform.tenants(id), chunk_id uuid NOT NULL, content_hash char(64) NOT NULL, embedding vector(3) NOT NULL, search_text text NOT NULL, source_kind text NOT NULL DEFAULT 'technical-fixture', created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tenant_id, chunk_id));
CREATE INDEX IF NOT EXISTS technical_rag_chunks_fts ON platform.technical_rag_chunks USING gin (to_tsvector('simple', search_text));
ALTER TABLE platform.technical_rag_chunks ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.technical_rag_chunks FORCE ROW LEVEL SECURITY;
CREATE POLICY technical_rag_chunks_isolation ON platform.technical_rag_chunks USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, DELETE ON platform.technical_rag_chunks TO bear_lore_runtime;
