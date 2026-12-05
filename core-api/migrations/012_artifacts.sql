CREATE TABLE IF NOT EXISTS platform.artifacts (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  work_id uuid NULL REFERENCES platform.works(id) ON DELETE SET NULL,
  filename text NOT NULL CHECK (char_length(btrim(filename)) BETWEEN 1 AND 255),
  mime_type text NOT NULL CHECK (char_length(btrim(mime_type)) BETWEEN 3 AND 120),
  size_bytes bigint NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 26214400),
  uploaded_size_bytes bigint NULL,
  uploaded_sha256 text NULL,
  sha256 text NULL CHECK (sha256 IS NULL OR sha256 ~ '^[0-9a-f]{64}$'),
  quarantine_key text NOT NULL UNIQUE,
  storage_key text NULL UNIQUE,
  status text NOT NULL CHECK (status IN ('UPLOAD_PENDING', 'QUARANTINED', 'SCANNING', 'AVAILABLE', 'REJECTED')),
  scan_result text NULL,
  version integer NOT NULL DEFAULT 1,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS artifacts_by_workspace ON platform.artifacts(workspace_id, created_at DESC);

REVOKE ALL ON platform.artifacts FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.artifacts TO bear_lore_runtime;
