CREATE TABLE auth_login_attempts (
    id UUID PRIMARY KEY,
    username_fingerprint BYTEA NOT NULL,
    ip_address INET,
    outcome TEXT NOT NULL
        CHECK (
            outcome IN (
                'PASSWORD_FAILURE',
                'CAPTCHA_FAILURE',
                'RATE_LIMITED',
                'ACCOUNT_DISABLED',
                'SUCCESS'
            )
        ),
    request_id TEXT,
    attempted_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_auth_login_username_window
    ON auth_login_attempts(username_fingerprint, attempted_at DESC);

CREATE INDEX idx_auth_login_ip_window
    ON auth_login_attempts(ip_address, attempted_at DESC)
    WHERE ip_address IS NOT NULL;

CREATE INDEX idx_auth_login_attempt_cleanup
    ON auth_login_attempts(attempted_at);
