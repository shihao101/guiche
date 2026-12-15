ALTER TABLE skill_versions
    ADD COLUMN content BYTEA NOT NULL DEFAULT ''::bytea;

ALTER TABLE skill_versions
    ADD CONSTRAINT skill_versions_content_size
    CHECK (octet_length(content) <= 20480);
