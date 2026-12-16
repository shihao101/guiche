ALTER TABLE memory_versions
    ADD COLUMN valid_until TIMESTAMPTZ;

COMMENT ON COLUMN memory_versions.valid_until IS
    'Validity boundary captured for this immutable Memory version; NULL means no expiry.';
