ALTER TABLE authorizations
    ADD COLUMN authorization_source TEXT NOT NULL DEFAULT 'USER_ATTESTATION'
        CHECK (authorization_source IN ('USER_ATTESTATION', 'DOCUMENT_REFERENCE')),
    ADD COLUMN authorization_note TEXT NOT NULL DEFAULT '',
    ADD COLUMN confirmed_by_user_id UUID REFERENCES user_accounts(id),
    ADD COLUMN confirmed_at TIMESTAMPTZ,
    ADD COLUMN revoked_by_user_id UUID REFERENCES user_accounts(id),
    ADD COLUMN revoked_at TIMESTAMPTZ,
    ADD COLUMN revocation_reason TEXT;

CREATE INDEX idx_authorizations_confirmed
    ON authorizations(project_id, status, confirmed_at DESC);
