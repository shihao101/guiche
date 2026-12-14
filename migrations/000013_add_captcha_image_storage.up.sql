ALTER TABLE auth_captcha_challenges
    ADD COLUMN image_png BYTEA;

ALTER TABLE auth_captcha_challenges
    ADD CONSTRAINT chk_auth_captcha_image_size
    CHECK (image_png IS NULL OR octet_length(image_png) BETWEEN 1 AND 65536);
