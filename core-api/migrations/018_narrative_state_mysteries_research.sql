CREATE TABLE IF NOT EXISTS platform.character_states (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  state_key text NOT NULL CHECK (char_length(btrim(state_key)) BETWEEN 1 AND 80),
  state_value text NOT NULL CHECK (char_length(btrim(state_value)) BETWEEN 1 AND 120),
  certainty text NOT NULL DEFAULT 'CONFIRMED' CHECK (certainty IN ('CONFIRMED', 'PROBABLE', 'POSSIBLE', 'ALLEGED', 'SUSPECTED', 'INDETERMINATE', 'REFUTED')),
  narrative_position integer NULL,
  chronological_date text NULL,
  source_event_id uuid NULL REFERENCES platform.narrative_events(id) ON DELETE SET NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.character_knowledge (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  entity_id uuid NOT NULL REFERENCES platform.entities(id) ON DELETE CASCADE,
  topic text NOT NULL CHECK (char_length(btrim(topic)) BETWEEN 1 AND 160),
  fact_summary text NOT NULL DEFAULT '',
  knows boolean NOT NULL DEFAULT true,
  learned_at_position integer NOT NULL DEFAULT 1,
  revelation_id uuid NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.event_causalities (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  cause_event_id uuid NOT NULL REFERENCES platform.narrative_events(id) ON DELETE CASCADE,
  effect_event_id uuid NOT NULL REFERENCES platform.narrative_events(id) ON DELETE CASCADE,
  relation_type text NOT NULL DEFAULT 'CAUSAL' CHECK (relation_type IN ('CAUSAL', 'COINCIDENCE')),
  certainty text NOT NULL DEFAULT 'CONFIRMED' CHECK (certainty IN ('CONFIRMED', 'PROBABLE', 'POSSIBLE', 'ALLEGED', 'SUSPECTED', 'INDETERMINATE', 'REFUTED')),
  note text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, cause_event_id, effect_event_id)
);

CREATE TABLE IF NOT EXISTS platform.mysteries (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  scope_type text NOT NULL CHECK (scope_type IN ('WORKSPACE', 'UNIVERSE', 'WORK')),
  scope_id uuid NOT NULL,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  question text NOT NULL DEFAULT '',
  initial_evidence_id uuid NULL REFERENCES platform.evidences(id) ON DELETE SET NULL,
  status text NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'RESOLVED')),
  resolution_note text NOT NULL DEFAULT '',
  resolved_at timestamptz NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.mystery_clues (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  mystery_id uuid NOT NULL REFERENCES platform.mysteries(id) ON DELETE CASCADE,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  description text NOT NULL DEFAULT '',
  evidence_id uuid NULL REFERENCES platform.evidences(id) ON DELETE SET NULL,
  narrative_position integer NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.mystery_revelations (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  mystery_id uuid NOT NULL REFERENCES platform.mysteries(id) ON DELETE CASCADE,
  summary text NOT NULL CHECK (char_length(btrim(summary)) BETWEEN 1 AND 1000),
  narrative_position integer NOT NULL DEFAULT 1,
  clue_ids jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.research_sources (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 240),
  author text NOT NULL DEFAULT '',
  source_type text NOT NULL DEFAULT 'BOOK' CHECK (source_type IN ('BOOK', 'ARTICLE', 'WEB', 'DOCUMENT', 'OTHER')),
  url text NOT NULL DEFAULT '',
  metadata_json jsonb NOT NULL DEFAULT '{}'::jsonb,
  version integer NOT NULL DEFAULT 1,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.source_artifacts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  source_id uuid NOT NULL REFERENCES platform.research_sources(id) ON DELETE CASCADE,
  artifact_id uuid NOT NULL REFERENCES platform.artifacts(id) ON DELETE CASCADE,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, source_id, artifact_id)
);

CREATE TABLE IF NOT EXISTS platform.source_extracts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  source_id uuid NOT NULL REFERENCES platform.research_sources(id) ON DELETE CASCADE,
  artifact_id uuid NULL REFERENCES platform.artifacts(id) ON DELETE SET NULL,
  extracted_text text NOT NULL,
  content_sha256 text NOT NULL,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.research_notes (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  source_id uuid NULL REFERENCES platform.research_sources(id) ON DELETE SET NULL,
  note_type text NOT NULL DEFAULT 'FACT' CHECK (note_type IN ('FACT', 'HYPOTHESIS', 'QUOTE', 'SUMMARY')),
  title text NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 200),
  body text NOT NULL DEFAULT '',
  reference_label text NOT NULL DEFAULT '',
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.scene_research_links (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  note_id uuid NULL REFERENCES platform.research_notes(id) ON DELETE CASCADE,
  source_id uuid NULL REFERENCES platform.research_sources(id) ON DELETE CASCADE,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS platform.content_chunks (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  source_kind text NOT NULL CHECK (source_kind IN ('SCENE', 'SOURCE_EXTRACT', 'NOTE')),
  source_id uuid NOT NULL,
  content_sha256 text NOT NULL,
  chunk_index integer NOT NULL,
  chunk_text text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (workspace_id, source_kind, source_id, content_sha256, chunk_index)
);

REVOKE ALL ON platform.character_states, platform.character_knowledge, platform.event_causalities, platform.mysteries, platform.mystery_clues, platform.mystery_revelations, platform.research_sources, platform.source_artifacts, platform.source_extracts, platform.research_notes, platform.scene_research_links, platform.content_chunks FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.character_states, platform.character_knowledge, platform.event_causalities, platform.mysteries, platform.mystery_clues, platform.mystery_revelations, platform.research_sources, platform.source_artifacts, platform.source_extracts, platform.research_notes, platform.scene_research_links, platform.content_chunks TO bear_lore_runtime;
