-- Older Runtime code represented unlimited Agent count/concurrency with
-- MaxInt64. Normalize persisted counters to the canonical zero/unlimited value.
UPDATE runtime_budget_counters
SET max_amount = 0,
    updated_at = NOW()
WHERE resource_type IN ('AGENT_COUNT', 'CONCURRENCY')
  AND max_amount = 9223372036854775807;
