CREATE TABLE IF NOT EXISTS platform.artifact_records (
  tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
  artifact_id uuid NOT NULL,
  version integer NOT NULL CHECK (version > 0),
  storage_key text NOT NULL UNIQUE,
  bucket_name text NOT NULL CHECK (bucket_name IN ('artifacts', 'temporary', 'quarantine', 'backups')),
  sha256 char(64) NOT NULL,
  size_bytes bigint NOT NULL CHECK (size_bytes >= 0),
  status text NOT NULL CHECK (status IN ('quarantine', 'available', 'rejected')),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, artifact_id, version)
);

ALTER TABLE platform.artifact_records ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.artifact_records FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS artifact_records_isolation ON platform.artifact_records;
CREATE POLICY artifact_records_isolation ON platform.artifact_records
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.artifact_records TO bear_lore_runtime;
