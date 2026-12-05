ALTER TABLE platform.content_chunks
  ADD COLUMN IF NOT EXISTS invalidated_at timestamptz NULL;

CREATE TABLE IF NOT EXISTS platform.chunk_embeddings (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  chunk_id uuid NOT NULL REFERENCES platform.content_chunks(id) ON DELETE CASCADE,
  model_name text NOT NULL,
  dimensions integer NOT NULL CHECK (dimensions > 0),
  vector_json jsonb NOT NULL,
  content_sha256 text NOT NULL,
  invalidated_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, chunk_id, model_name, dimensions)
);

CREATE TABLE IF NOT EXISTS platform.ai_provider_configs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  provider_code text NOT NULL CHECK (provider_code IN ('mock', 'openai', 'anthropic', 'qwen')),
  enabled boolean NOT NULL DEFAULT false,
  secret_configured boolean NOT NULL DEFAULT false,
  allowed_models jsonb NOT NULL DEFAULT '[]'::jsonb,
  updated_by text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, provider_code)
);

CREATE TABLE IF NOT EXISTS platform.ai_skill_policies (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  skill_name text NOT NULL CHECK (char_length(btrim(skill_name)) BETWEEN 1 AND 100),
  provider_code text NOT NULL,
  model_name text NOT NULL,
  updated_by text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, skill_name)
);

CREATE TABLE IF NOT EXISTS platform.ai_prompt_versions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  skill_name text NOT NULL,
  version_tag text NOT NULL,
  template_text text NOT NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, skill_name, version_tag)
);

CREATE TABLE IF NOT EXISTS platform.ai_budgets (
  workspace_id uuid PRIMARY KEY REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  limit_cents bigint NOT NULL DEFAULT 1000 CHECK (limit_cents >= 0),
  reserved_cents bigint NOT NULL DEFAULT 0 CHECK (reserved_cents >= 0),
  spent_cents bigint NOT NULL DEFAULT 0 CHECK (spent_cents >= 0),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.ai_usage_ledger (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  idempotency_key text NOT NULL,
  job_id uuid NULL,
  provider_code text NOT NULL,
  model_name text NOT NULL,
  prompt_version text NOT NULL DEFAULT '',
  tokens_in integer NOT NULL DEFAULT 0,
  tokens_out integer NOT NULL DEFAULT 0,
  cost_cents integer NULL,
  cost_unknown boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, idempotency_key)
);

CREATE TABLE IF NOT EXISTS platform.ai_jobs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  created_by text NOT NULL,
  skill_name text NOT NULL,
  prompt_version text NOT NULL DEFAULT '',
  provider_code text NOT NULL DEFAULT 'mock',
  model_name text NOT NULL DEFAULT 'bear-lore-mock',
  status text NOT NULL DEFAULT 'QUEUED' CHECK (status IN ('QUEUED', 'RUNNING', 'COMPLETED', 'CANCELLED')),
  incurred_cost_cents integer NOT NULL DEFAULT 0,
  result_json jsonb NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  cancelled_at timestamptz NULL
);

CREATE TABLE IF NOT EXISTS platform.ai_conversations (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  owner_subject text NOT NULL,
  work_id uuid NULL REFERENCES platform.works(id) ON DELETE SET NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  created_at timestamptz NOT NULL DEFAULT now()
);

REVOKE ALL ON platform.chunk_embeddings, platform.ai_provider_configs, platform.ai_skill_policies, platform.ai_prompt_versions, platform.ai_budgets, platform.ai_usage_ledger, platform.ai_jobs, platform.ai_conversations FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.chunk_embeddings, platform.ai_provider_configs, platform.ai_skill_policies, platform.ai_prompt_versions, platform.ai_budgets, platform.ai_usage_ledger, platform.ai_jobs, platform.ai_conversations TO bear_lore_runtime;
