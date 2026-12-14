-- Development and isolated test databases only.
DROP TABLE IF EXISTS coverage_events;
DROP TABLE IF EXISTS finding_evidence;
DROP TABLE IF EXISTS findings;
ALTER TABLE coverage_items
    DROP CONSTRAINT IF EXISTS fk_coverage_latest_evidence;
DROP TABLE IF EXISTS evidence;
DROP TABLE IF EXISTS coverage_items;
