CREATE INDEX idx_agent_delegations_parent_lineage
    ON agent_delegations(parent_delegation_id, status, created_at)
    WHERE parent_delegation_id IS NOT NULL;

CREATE INDEX idx_agent_messages_delivery_retry
    ON agent_messages(receiver_agent_run_id, status, lease_until, expires_at, created_at)
    WHERE status IN ('PENDING','PROCESSING');
