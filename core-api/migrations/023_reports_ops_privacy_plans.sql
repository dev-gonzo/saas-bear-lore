CREATE TABLE IF NOT EXISTS platform.workspace_audit_events (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  actor_subject text NOT NULL,
  action text NOT NULL,
  target_ref text NOT NULL DEFAULT '',
  metadata_json jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.user_notifications (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  recipient_subject text NOT NULL,
  kind text NOT NULL,
  title text NOT NULL,
  job_id uuid NULL,
  read_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.account_deletion_requests (
  id uuid PRIMARY KEY,
  subject text NOT NULL,
  workspace_id uuid NULL REFERENCES platform.workspaces(id) ON DELETE SET NULL,
  status text NOT NULL DEFAULT 'REQUESTED' CHECK (status IN ('REQUESTED', 'EXECUTED', 'REJECTED')),
  legal_exceptions_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  requested_at timestamptz NOT NULL DEFAULT now(),
  executed_at timestamptz NULL
);

CREATE TABLE IF NOT EXISTS platform.commercial_plans (
  id uuid PRIMARY KEY,
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  active boolean NOT NULL DEFAULT true,
  monthly_ai_credits integer NOT NULL DEFAULT 0,
  storage_quota_bytes bigint NOT NULL DEFAULT 1073741824,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.workspace_plan_assignments (
  workspace_id uuid PRIMARY KEY REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  plan_id uuid NOT NULL REFERENCES platform.commercial_plans(id),
  assigned_by text NOT NULL,
  assigned_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.workspace_audit_events, platform.user_notifications, platform.account_deletion_requests, platform.commercial_plans, platform.workspace_plan_assignments FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.workspace_audit_events, platform.user_notifications, platform.account_deletion_requests, platform.commercial_plans, platform.workspace_plan_assignments TO bear_lore_runtime;
