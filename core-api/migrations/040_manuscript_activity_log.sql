CREATE TABLE IF NOT EXISTS platform.manuscript_activity_log (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL,
  event_type text NOT NULL CHECK (event_type IN ('SAVE','EXPORT')),
  manuscript_id uuid NOT NULL,
  manuscript_name text NOT NULL,
  work_id uuid NULL,
  section_id uuid NULL,
  section_name text NOT NULL DEFAULT '',
  happened_at timestamptz NOT NULL DEFAULT now(),
  word_count integer NOT NULL DEFAULT 0 CHECK (word_count >= 0),
  word_delta integer NOT NULL DEFAULT 0,
  words_added integer NOT NULL DEFAULT 0 CHECK (words_added >= 0),
  words_removed integer NOT NULL DEFAULT 0 CHECK (words_removed >= 0),
  character_count integer NOT NULL DEFAULT 0 CHECK (character_count >= 0),
  export_format text NULL,
  export_extension text NULL,
  export_scope text NULL,
  section_count integer NULL CHECK (section_count IS NULL OR section_count >= 0),
  file_size_bytes bigint NULL CHECK (file_size_bytes IS NULL OR file_size_bytes >= 0),
  actor_id text NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS manuscript_activity_log_workspace_event_date_idx
  ON platform.manuscript_activity_log (workspace_id, event_type, happened_at DESC);

REVOKE ALL ON platform.manuscript_activity_log FROM PUBLIC;
GRANT SELECT, INSERT ON platform.manuscript_activity_log TO bear_lore_runtime;
