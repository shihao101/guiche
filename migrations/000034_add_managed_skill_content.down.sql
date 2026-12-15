ALTER TABLE skill_versions
    DROP CONSTRAINT IF EXISTS skill_versions_content_size;

ALTER TABLE skill_versions
    DROP COLUMN IF EXISTS content;
