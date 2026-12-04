ALTER TABLE platform.universes ADD COLUMN IF NOT EXISTS archived_at timestamptz;
CREATE INDEX IF NOT EXISTS universes_active_by_workspace ON platform.universes(workspace_id, created_at DESC) WHERE archived_at IS NULL;
