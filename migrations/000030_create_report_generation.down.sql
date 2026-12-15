DROP INDEX IF EXISTS uq_report_artifact_job_format;
DROP INDEX IF EXISTS idx_artifacts_report_version;
ALTER TABLE artifacts DROP CONSTRAINT IF EXISTS ck_report_artifact_references;
ALTER TABLE artifacts
    DROP CONSTRAINT IF EXISTS fk_artifacts_report_snapshot,
    DROP CONSTRAINT IF EXISTS fk_artifacts_generation_job,
    DROP CONSTRAINT IF EXISTS fk_artifacts_report_version,
    DROP CONSTRAINT IF EXISTS fk_artifacts_report,
    DROP COLUMN IF EXISTS file_format,
    DROP COLUMN IF EXISTS snapshot_id,
    DROP COLUMN IF EXISTS generation_job_id,
    DROP COLUMN IF EXISTS report_version_id,
    DROP COLUMN IF EXISTS report_id;

ALTER TABLE reports DROP CONSTRAINT IF EXISTS fk_reports_current_version;
DROP TABLE IF EXISTS report_generation_jobs;
DROP TABLE IF EXISTS report_versions;
DROP TRIGGER IF EXISTS trg_report_snapshots_immutable ON report_snapshots;
DROP FUNCTION IF EXISTS prevent_report_snapshot_mutation();
DROP TABLE IF EXISTS report_snapshots;
DROP TABLE IF EXISTS reports;
