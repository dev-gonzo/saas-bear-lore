ALTER TABLE platform.artifacts
  ADD COLUMN IF NOT EXISTS name text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS description text NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS tags text[] NOT NULL DEFAULT '{}',
  ADD COLUMN IF NOT EXISTS trashed_at timestamptz NULL,
  ADD COLUMN IF NOT EXISTS current_version_number integer NOT NULL DEFAULT 1;

UPDATE platform.artifacts SET name = filename WHERE name = '';

CREATE TABLE IF NOT EXISTS platform.artifact_versions (
  id uuid PRIMARY KEY,
  artifact_id uuid NOT NULL REFERENCES platform.artifacts(id) ON DELETE CASCADE,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  version_number integer NOT NULL CHECK (version_number >= 1),
  size_bytes bigint NOT NULL CHECK (size_bytes > 0 AND size_bytes <= 26214400),
  mime_type text NOT NULL,
  uploaded_size_bytes bigint NULL,
  uploaded_sha256 text NULL,
  sha256 text NULL CHECK (sha256 IS NULL OR sha256 ~ '^[0-9a-f]{64}$'),
  quarantine_key text NOT NULL UNIQUE,
  storage_key text NULL UNIQUE,
  status text NOT NULL CHECK (status IN ('UPLOAD_PENDING', 'QUARANTINED', 'SCANNING', 'AVAILABLE', 'REJECTED')),
  scan_result text NULL,
  is_current boolean NOT NULL DEFAULT false,
  created_by text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (artifact_id, version_number)
);

INSERT INTO platform.artifact_versions (id, artifact_id, workspace_id, version_number, size_bytes, mime_type, uploaded_size_bytes, uploaded_sha256, sha256, quarantine_key, storage_key, status, scan_result, is_current, created_by, created_at)
SELECT id, id, workspace_id, 1, size_bytes, mime_type, uploaded_size_bytes, uploaded_sha256, sha256, quarantine_key, storage_key, status, scan_result, true, created_by, created_at
FROM platform.artifacts
ON CONFLICT (artifact_id, version_number) DO NOTHING;

CREATE TABLE IF NOT EXISTS platform.artifact_derivations (
  id uuid PRIMARY KEY,
  workspace_id uuid NOT NULL REFERENCES platform.workspaces(id) ON DELETE CASCADE,
  source_artifact_id uuid NOT NULL REFERENCES platform.artifacts(id) ON DELETE CASCADE,
  source_version_number integer NOT NULL,
  derived_artifact_id uuid NOT NULL REFERENCES platform.artifacts(id) ON DELETE CASCADE,
  transformation_type text NOT NULL CHECK (char_length(btrim(transformation_type)) BETWEEN 1 AND 80),
  invalidated_at timestamptz NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (source_artifact_id, source_version_number, derived_artifact_id)
);

REVOKE ALL ON platform.artifact_versions FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.artifact_versions TO bear_lore_runtime;
REVOKE ALL ON platform.artifact_derivations FROM PUBLIC;
GRANT SELECT, INSERT, UPDATE, DELETE ON platform.artifact_derivations TO bear_lore_runtime;
