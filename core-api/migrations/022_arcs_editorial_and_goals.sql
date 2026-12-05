CREATE TABLE IF NOT EXISTS platform.narrative_arcs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  plan_id uuid NOT NULL REFERENCES platform.narrative_plans(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  entity_id uuid NULL REFERENCES platform.entities(id) ON DELETE SET NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  description text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.arc_stages (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  arc_id uuid NOT NULL REFERENCES platform.narrative_arcs(id) ON DELETE CASCADE,
  planned_item_id uuid NULL REFERENCES platform.planned_items(id) ON DELETE SET NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  stage_order integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.planned_event_links (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  planned_item_id uuid NOT NULL REFERENCES platform.planned_items(id) ON DELETE CASCADE,
  event_id uuid NOT NULL REFERENCES platform.narrative_events(id) ON DELETE CASCADE,
  status text NOT NULL DEFAULT 'ALIGNED' CHECK (status IN ('ALIGNED', 'DIVERGED')),
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, planned_item_id, event_id)
);

CREATE TABLE IF NOT EXISTS platform.authorial_guidelines (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  scope_type text NOT NULL CHECK (scope_type IN ('WORKSPACE', 'UNIVERSE', 'WORK')),
  scope_id uuid NOT NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  rule_text text NOT NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.authorial_vocabulary (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  scope_type text NOT NULL CHECK (scope_type IN ('WORKSPACE', 'UNIVERSE', 'WORK')),
  scope_id uuid NOT NULL,
  term text NOT NULL CHECK (char_length(btrim(term)) BETWEEN 1 AND 120),
  note text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.editorial_reviews (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  revision_number integer NOT NULL,
  review_kind text NOT NULL CHECK (review_kind IN ('GRAMMAR', 'STYLE', 'PACING', 'DIALOGUE', 'CHARACTER_COHERENCE', 'STRUCTURE', 'CRITICAL_READING')),
  status text NOT NULL DEFAULT 'COMPLETED',
  summary_json jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.editorial_suggestions (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  review_id uuid NOT NULL REFERENCES platform.editorial_reviews(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  base_revision_number integer NOT NULL,
  category text NOT NULL,
  observation text NOT NULL,
  original_excerpt text NOT NULL,
  proposed_text text NOT NULL,
  edited_text text NULL,
  rationale text NOT NULL,
  is_interpretation boolean NOT NULL DEFAULT false,
  status text NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'ACCEPTED', 'REJECTED')),
  applied_revision_number integer NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.writing_goals (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  target_words integer NOT NULL CHECK (target_words > 0),
  deadline text NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, work_id)
);

REVOKE ALL ON platform.narrative_arcs, platform.arc_stages, platform.planned_event_links, platform.authorial_guidelines, platform.authorial_vocabulary, platform.editorial_reviews, platform.editorial_suggestions, platform.writing_goals FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.narrative_arcs, platform.arc_stages, platform.planned_event_links, platform.authorial_guidelines, platform.authorial_vocabulary, platform.editorial_reviews, platform.editorial_suggestions, platform.writing_goals TO bear_lore_runtime;
