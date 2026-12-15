-- Keep historical Agent Run foreign keys valid when rolling back the profile seed.
UPDATE agent_profiles SET enabled = FALSE, updated_at = NOW()
WHERE name = 'API_EVIDENCE_REVIEWER' AND project_id IS NULL;
