-- Restore the legacy unlimited sentinel for older Runtime versions.
UPDATE runtime_budget_counters
SET max_amount = 9223372036854775807,
    updated_at = NOW()
WHERE resource_type IN ('AGENT_COUNT', 'CONCURRENCY')
  AND max_amount = 0;
