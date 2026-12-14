-- Development and isolated test databases only.
DROP TABLE IF EXISTS llm_invocations;
DROP TABLE IF EXISTS model_capability_snapshots;
ALTER TABLE model_configs
    DROP COLUMN IF EXISTS capability_verified_at,
    DROP COLUMN IF EXISTS capability_source;
ALTER TABLE model_providers
    DROP COLUMN IF EXISTS last_test_status,
    DROP COLUMN IF EXISTS last_tested_at,
    DROP COLUMN IF EXISTS configuration_version;
