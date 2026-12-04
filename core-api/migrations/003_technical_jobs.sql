CREATE TABLE IF NOT EXISTS platform.technical_jobs (
  tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
  idempotency_key text NOT NULL CHECK (length(idempotency_key) BETWEEN 16 AND 128),
  task_id text NOT NULL,
  status text NOT NULL CHECK (status IN ('succeeded', 'failed')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, idempotency_key)
);
ALTER TABLE platform.technical_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.technical_jobs FORCE ROW LEVEL SECURITY;
CREATE POLICY technical_jobs_isolation ON platform.technical_jobs USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid) WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE ON platform.technical_jobs TO bear_lore_runtime;
