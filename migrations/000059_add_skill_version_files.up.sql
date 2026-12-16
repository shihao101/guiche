-- Resource files are immutable members of a validated Skill version.
-- Imported scripts are stored as inert data and are never automatically executed.
ALTER TABLE skill_versions
    DROP CONSTRAINT IF EXISTS skill_versions_content_size;

CREATE TABLE skill_version_files (
    id UUID PRIMARY KEY,
    skill_version_id UUID NOT NULL REFERENCES skill_versions(id) ON DELETE CASCADE,
    relative_path TEXT NOT NULL CHECK (relative_path <> ''),
    resource_type TEXT NOT NULL CHECK (resource_type IN ('REFERENCE', 'ASSET', 'SCRIPT', 'OTHER')),
    media_type TEXT NOT NULL DEFAULT 'application/octet-stream',
    size_bytes BIGINT NOT NULL CHECK (size_bytes >= 0),
    content_hash TEXT NOT NULL CHECK (content_hash ~ '^[0-9a-f]{64}$'),
    content BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT skill_version_files_content_size CHECK (size_bytes = octet_length(content)),
    UNIQUE (skill_version_id, relative_path)
);

CREATE INDEX idx_skill_version_files_version
    ON skill_version_files(skill_version_id, relative_path);
