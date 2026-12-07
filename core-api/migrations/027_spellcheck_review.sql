CREATE TABLE IF NOT EXISTS platform.personal_dictionary_terms (
  id uuid PRIMARY KEY,
  subject text NOT NULL,
  term text NOT NULL CHECK (char_length(btrim(term)) BETWEEN 1 AND 120),
  normalized_term text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (subject, normalized_term)
);

CREATE INDEX IF NOT EXISTS personal_dictionary_subject ON platform.personal_dictionary_terms(subject, created_at DESC);

CREATE TABLE IF NOT EXISTS platform.work_dictionary_terms (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  term text NOT NULL CHECK (char_length(btrim(term)) BETWEEN 1 AND 120),
  normalized_term text NOT NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (work_id, normalized_term)
);

CREATE INDEX IF NOT EXISTS work_dictionary_work ON platform.work_dictionary_terms(work_id, created_at DESC);

CREATE TABLE IF NOT EXISTS platform.review_preferences (
  subject text NOT NULL,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  language text NOT NULL DEFAULT 'pt-BR' CHECK (char_length(btrim(language)) BETWEEN 2 AND 20),
  auto_review boolean NOT NULL DEFAULT true,
  disabled_rules jsonb NOT NULL DEFAULT '[]'::jsonb,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (subject, work_id)
);

CREATE TABLE IF NOT EXISTS platform.manuscript_review_jobs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  manuscript_id uuid NOT NULL REFERENCES platform.manuscripts(id) ON DELETE CASCADE,
  subject text NOT NULL,
  language text NOT NULL DEFAULT 'pt-BR',
  status text NOT NULL CHECK (status IN ('QUEUED', 'RUNNING', 'COMPLETED', 'CANCELLED', 'FAILED')),
  total_chapters integer NOT NULL DEFAULT 0,
  processed_chapters integer NOT NULL DEFAULT 0,
  results_json jsonb NOT NULL DEFAULT '[]'::jsonb,
  error_message text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS review_jobs_by_work ON platform.manuscript_review_jobs(work_id, created_at DESC);

REVOKE ALL ON platform.personal_dictionary_terms, platform.work_dictionary_terms, platform.review_preferences, platform.manuscript_review_jobs FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.personal_dictionary_terms, platform.work_dictionary_terms, platform.review_preferences, platform.manuscript_review_jobs TO bear_lore_runtime;
