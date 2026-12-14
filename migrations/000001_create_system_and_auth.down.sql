-- Development and isolated test databases only.
-- Production rollback of user/session data requires an explicit operator decision.

DROP TABLE IF EXISTS system_audit_events;
DROP TABLE IF EXISTS system_settings;
DROP TABLE IF EXISTS auth_captcha_challenges;
DROP TABLE IF EXISTS auth_sessions;
DROP TABLE IF EXISTS user_accounts;
DROP TABLE IF EXISTS workspaces;
