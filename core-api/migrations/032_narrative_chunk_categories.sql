ALTER TABLE platform.chapter_chunks
  ADD COLUMN IF NOT EXISTS chunk_type text NOT NULL DEFAULT 'PARAGRAPH';

ALTER TABLE platform.chapter_chunk_embeddings
  ADD COLUMN IF NOT EXISTS chunk_type text NOT NULL DEFAULT 'PARAGRAPH';
DO $$
DECLARE constraint_name text;
BEGIN
  FOR constraint_name IN
    SELECT conname FROM pg_constraint
    WHERE conrelid = 'platform.chapter_chunk_embeddings'::regclass
      AND ((contype = 'f' AND pg_get_constraintdef(oid) LIKE 'FOREIGN KEY (workspace_id, section_id, chunk_index)%')
        OR (contype = 'u' AND pg_get_constraintdef(oid) LIKE 'UNIQUE (workspace_id, section_id, chunk_index, model_name, content_sha256)%'))
  LOOP
    EXECUTE format('ALTER TABLE platform.chapter_chunk_embeddings DROP CONSTRAINT %I', constraint_name);
  END LOOP;
END $$;

ALTER TABLE platform.chapter_chunks
  DROP CONSTRAINT IF EXISTS chapter_chunks_workspace_id_section_id_chunk_index_key;
ALTER TABLE platform.chapter_chunks
  ADD CONSTRAINT chapter_chunks_type_index_unique UNIQUE (workspace_id, section_id, chunk_type, chunk_index);
ALTER TABLE platform.chapter_chunks
  ADD CONSTRAINT chapter_chunks_type_check CHECK (chunk_type IN ('CHAPTER', 'PARAGRAPH', 'EVENT', 'CHARACTER', 'OBJECT', 'LOCATION'));

ALTER TABLE platform.chapter_chunk_embeddings
  ADD CONSTRAINT chapter_chunk_embeddings_chunk_type_unique
    UNIQUE (workspace_id, section_id, chunk_type, chunk_index, model_name, content_sha256);
ALTER TABLE platform.chapter_chunk_embeddings
  ADD CONSTRAINT chapter_chunk_embeddings_chunk_type_fk
    FOREIGN KEY (workspace_id, section_id, chunk_type, chunk_index)
    REFERENCES platform.chapter_chunks(workspace_id, section_id, chunk_type, chunk_index) ON DELETE CASCADE;
ALTER TABLE platform.chapter_chunk_embeddings
  ADD CONSTRAINT chapter_chunk_embeddings_type_check CHECK (chunk_type IN ('CHAPTER', 'PARAGRAPH', 'EVENT', 'CHARACTER', 'OBJECT', 'LOCATION'));

ALTER TABLE platform.chapter_chunks
  DROP COLUMN IF EXISTS search_tsv;
ALTER TABLE platform.chapter_chunks
  ADD COLUMN search_tsv tsvector GENERATED ALWAYS AS (
    to_tsvector(
      'portuguese',
      coalesce(chapter_title, '') || ' ' || coalesce(chunk_type, '') || ' ' ||
      coalesce(summary, '') || ' ' || coalesce(content, '') || ' ' ||
      coalesce(entities_json::text, '') || ' ' || coalesce(events_json::text, '') || ' ' ||
      coalesce(relations_json::text, '')
    )
  ) STORED;

CREATE INDEX IF NOT EXISTS chapter_chunks_tsv_idx ON platform.chapter_chunks USING gin(search_tsv);
CREATE UNIQUE INDEX IF NOT EXISTS entities_workspace_id_id_unique ON platform.entities (workspace_id, id);

CREATE TABLE IF NOT EXISTS platform.chapter_chunk_entity_refs (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NOT NULL REFERENCES platform.works(id) ON DELETE CASCADE,
  section_id uuid NOT NULL REFERENCES platform.manuscript_sections(id) ON DELETE CASCADE,
  chunk_type text NOT NULL,
  chunk_index integer NOT NULL,
  entity_id uuid NOT NULL,
  link_role text NOT NULL DEFAULT 'MENTION' CHECK (link_role IN ('MENTION', 'ACTOR', 'TARGET', 'LOCATION', 'PARTICIPANT')),
  surface_text text NOT NULL DEFAULT '',
  anchor_from integer NULL CHECK (anchor_from IS NULL OR anchor_from >= 0),
  anchor_to integer NULL CHECK (anchor_to IS NULL OR anchor_to >= anchor_from),
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, entity_id) REFERENCES platform.entities(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, section_id, chunk_type, chunk_index)
    REFERENCES platform.chapter_chunks(workspace_id, section_id, chunk_type, chunk_index) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS chapter_chunk_entity_refs_entity_idx
  ON platform.chapter_chunk_entity_refs (workspace_id, entity_id, work_id, section_id);
DO $$
DECLARE constraint_name text;
BEGIN
  FOR constraint_name IN
    SELECT conname FROM pg_constraint
    WHERE conrelid = 'platform.chapter_chunk_entity_refs'::regclass
      AND contype = 'u'
      AND pg_get_constraintdef(oid) LIKE 'UNIQUE (workspace_id, section_id, chunk_type, chunk_index, entity_id, link_role, surface_text)%'
  LOOP
    EXECUTE format('ALTER TABLE platform.chapter_chunk_entity_refs DROP CONSTRAINT %I', constraint_name);
  END LOOP;
END $$;

ALTER TABLE platform.entity_merges
  ADD COLUMN IF NOT EXISTS moved_chunk_ref_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE platform.entity_merges
  ADD COLUMN IF NOT EXISTS moved_event_participant_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE platform.entity_merges
  ADD COLUMN IF NOT EXISTS moved_relationship_from_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE platform.entity_merges
  ADD COLUMN IF NOT EXISTS moved_relationship_to_ids jsonb NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE platform.entity_merges
  ADD COLUMN IF NOT EXISTS created_alias_ids jsonb NOT NULL DEFAULT '[]'::jsonb;

ALTER TABLE platform.entity_mentions
  ADD COLUMN IF NOT EXISTS origin text NOT NULL DEFAULT 'AUTHOR';
ALTER TABLE platform.entity_mentions
  ADD CONSTRAINT entity_mentions_origin_check CHECK (origin IN ('AUTHOR', 'CONTEXTUALIZATION'));
DROP INDEX IF EXISTS platform.entity_mentions_contextualization_unique;

ALTER TABLE platform.narrative_events
  ADD COLUMN IF NOT EXISTS origin text NOT NULL DEFAULT 'AUTHOR';
ALTER TABLE platform.narrative_events
  ADD CONSTRAINT narrative_events_origin_check CHECK (origin IN ('AUTHOR', 'CONTEXTUALIZATION'));
CREATE INDEX IF NOT EXISTS narrative_events_contextualization_idx
  ON platform.narrative_events (workspace_id, section_id, created_at)
  WHERE origin = 'CONTEXTUALIZATION';
CREATE UNIQUE INDEX IF NOT EXISTS narrative_events_workspace_id_id_unique ON platform.narrative_events (workspace_id, id);

CREATE TABLE IF NOT EXISTS platform.narrative_event_participants (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  event_id uuid NOT NULL,
  entity_id uuid NOT NULL,
  role text NOT NULL DEFAULT 'PARTICIPANT' CHECK (role IN ('ACTOR', 'TARGET', 'LOCATION', 'PARTICIPANT')),
  surface_text text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (workspace_id, event_id) REFERENCES platform.narrative_events(workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, entity_id) REFERENCES platform.entities(workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS narrative_event_participants_entity_idx
  ON platform.narrative_event_participants (workspace_id, entity_id, event_id);

REVOKE ALL ON platform.chapter_chunk_entity_refs FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.chapter_chunk_entity_refs TO bear_lore_runtime;
REVOKE ALL ON platform.narrative_event_participants FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.narrative_event_participants TO bear_lore_runtime;
