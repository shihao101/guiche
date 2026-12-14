-- Development and isolated test databases only.
DROP INDEX IF EXISTS idx_auth_captcha_ip_created;
ALTER TABLE auth_captcha_challenges
    DROP CONSTRAINT IF EXISTS chk_auth_captcha_image_size;

ALTER TABLE auth_captcha_challenges
    DROP COLUMN IF EXISTS image_png;
