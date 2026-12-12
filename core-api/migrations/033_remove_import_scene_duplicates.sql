DELETE FROM platform.chapter_contextualizations c
WHERE EXISTS (
  SELECT 1
  FROM platform.manuscript_sections s
  JOIN platform.manuscript_sections ch ON ch.id = s.parent_id
  WHERE s.id = c.section_id
    AND s.section_type = 'SCENE'
    AND s.title = 'Cena 1'
    AND ch.section_type = 'CHAPTER'
    AND s.archived_at IS NULL
    AND s.plain_text = ch.plain_text
    AND s.content_json = ch.content_json
);

DELETE FROM platform.chapter_chunks c
WHERE EXISTS (
  SELECT 1
  FROM platform.manuscript_sections s
  JOIN platform.manuscript_sections ch ON ch.id = s.parent_id
  WHERE s.id = c.section_id
    AND s.section_type = 'SCENE'
    AND s.title = 'Cena 1'
    AND ch.section_type = 'CHAPTER'
    AND s.archived_at IS NULL
    AND s.plain_text = ch.plain_text
    AND s.content_json = ch.content_json
);

DELETE FROM platform.entity_mentions m
WHERE m.origin = 'CONTEXTUALIZATION'
  AND EXISTS (
    SELECT 1
    FROM platform.manuscript_sections s
    JOIN platform.manuscript_sections ch ON ch.id = s.parent_id
    WHERE s.id = m.section_id
      AND s.section_type = 'SCENE'
      AND s.title = 'Cena 1'
      AND ch.section_type = 'CHAPTER'
      AND s.archived_at IS NULL
      AND s.plain_text = ch.plain_text
      AND s.content_json = ch.content_json
  );

DELETE FROM platform.narrative_events e
WHERE e.origin = 'CONTEXTUALIZATION'
  AND EXISTS (
    SELECT 1
    FROM platform.manuscript_sections s
    JOIN platform.manuscript_sections ch ON ch.id = s.parent_id
    WHERE s.id = e.section_id
      AND s.section_type = 'SCENE'
      AND s.title = 'Cena 1'
      AND ch.section_type = 'CHAPTER'
      AND s.archived_at IS NULL
      AND s.plain_text = ch.plain_text
      AND s.content_json = ch.content_json
  );

UPDATE platform.manuscript_sections s
SET archived_at = now(), updated_at = now()
FROM platform.manuscript_sections ch
WHERE ch.id = s.parent_id
  AND s.section_type = 'SCENE'
  AND s.title = 'Cena 1'
  AND ch.section_type = 'CHAPTER'
  AND s.archived_at IS NULL
  AND s.plain_text = ch.plain_text
  AND s.content_json = ch.content_json;
