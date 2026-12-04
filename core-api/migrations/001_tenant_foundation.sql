CREATE SCHEMA IF NOT EXISTS platform;

CREATE TABLE IF NOT EXISTS platform.tenants (
  id uuid PRIMARY KEY,
  slug text NOT NULL UNIQUE CHECK (slug <> '')
);

CREATE TABLE IF NOT EXISTS platform.tenant_probe (
  tenant_id uuid NOT NULL REFERENCES platform.tenants(id),
  probe_key text NOT NULL CHECK (probe_key <> ''),
  payload text NOT NULL,
  PRIMARY KEY (tenant_id, probe_key)
);

ALTER TABLE platform.tenant_probe ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform.tenant_probe FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_probe_isolation ON platform.tenant_probe;
CREATE POLICY tenant_probe_isolation ON platform.tenant_probe
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

GRANT USAGE ON SCHEMA platform TO bear_lore_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.tenant_probe TO bear_lore_runtime;

INSERT INTO platform.tenants (id, slug) VALUES
  ('11111111-1111-4111-8111-111111111111', 'tenant-a-fixture'),
  ('22222222-2222-4222-8222-222222222222', 'tenant-b-fixture')
ON CONFLICT (id) DO NOTHING;
