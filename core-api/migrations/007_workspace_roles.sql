ALTER TABLE platform.workspace_memberships
  DROP CONSTRAINT IF EXISTS workspace_memberships_role_check;

ALTER TABLE platform.workspace_memberships
  ADD CONSTRAINT workspace_memberships_role_check
  CHECK (role IN ('OWNER', 'EDITOR', 'REVIEWER', 'VIEWER'));
