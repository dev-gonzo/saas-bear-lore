CREATE TABLE IF NOT EXISTS platform.ai_credit_balances (
  workspace_id uuid PRIMARY KEY REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  balance_credits integer NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.ai_credit_ledger (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  delta_credits integer NOT NULL,
  reason text NOT NULL DEFAULT '',
  allow_negative boolean NOT NULL DEFAULT false,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.byok_configs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  provider_code text NOT NULL CHECK (provider_code IN ('openai', 'anthropic', 'qwen')),
  secret_configured boolean NOT NULL DEFAULT false,
  updated_by text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, provider_code)
);

CREATE TABLE IF NOT EXISTS platform.billing_subscriptions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  plan_id uuid NOT NULL REFERENCES platform.commercial_plans(id),
  status text NOT NULL DEFAULT 'SANDBOX_PENDING' CHECK (status IN ('SANDBOX_PENDING', 'ACTIVE', 'CANCEL_AT_PERIOD_END', 'CANCELLED')),
  sandbox boolean NOT NULL DEFAULT true,
  external_ref text NOT NULL DEFAULT '',
  cancel_at_period_end boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.billing_webhook_events (
  id uuid PRIMARY KEY,
  event_id text NOT NULL UNIQUE,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  event_type text NOT NULL,
  processed_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.import_extractions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  artifact_id uuid NULL,
  source_format text NOT NULL CHECK (source_format IN ('DOCX', 'PDF')),
  status text NOT NULL CHECK (status IN ('EXTRACTED', 'SCANNED_NEEDS_OCR', 'PROTECTED')),
  blocks_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  chapters_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  used_local_ai boolean NOT NULL DEFAULT false,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.ai_credit_balances, platform.ai_credit_ledger, platform.byok_configs, platform.billing_subscriptions, platform.billing_webhook_events, platform.import_extractions FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.ai_credit_balances, platform.ai_credit_ledger, platform.byok_configs, platform.billing_subscriptions, platform.billing_webhook_events, platform.import_extractions TO bear_lore_runtime;
