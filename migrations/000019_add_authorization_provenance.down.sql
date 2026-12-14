DROP INDEX IF EXISTS idx_authorizations_confirmed;
ALTER TABLE authorizations
    DROP COLUMN IF EXISTS revocation_reason,
    DROP COLUMN IF EXISTS revoked_at,
    DROP COLUMN IF EXISTS revoked_by_user_id,
    DROP COLUMN IF EXISTS confirmed_at,
    DROP COLUMN IF EXISTS confirmed_by_user_id,
    DROP COLUMN IF EXISTS authorization_note,
    DROP COLUMN IF EXISTS authorization_source;
