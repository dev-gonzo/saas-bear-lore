WITH ranked_active_jobs AS (
  SELECT
    id,
    row_number() OVER (
      PARTITION BY workspace_id, work_id
      ORDER BY created_at DESC, id DESC
    ) AS active_rank
  FROM platform.contextualization_jobs
  WHERE status IN ('QUEUED', 'RUNNING')
)
UPDATE platform.contextualization_jobs AS job
SET status = 'CANCELLED',
    current_chapter_title = '',
    error_message = 'Superseded by the latest active contextualization job for this manuscript',
    updated_at = now()
FROM ranked_active_jobs AS ranked
WHERE job.id = ranked.id
  AND ranked.active_rank > 1;

CREATE UNIQUE INDEX contextualization_jobs_one_active_per_work_idx
  ON platform.contextualization_jobs (workspace_id, work_id)
  WHERE status IN ('QUEUED', 'RUNNING');
