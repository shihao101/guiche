-- Restore the legacy Agent delegation and mailbox constraints.
ALTER TABLE agent_delegations
    DROP CONSTRAINT IF EXISTS agent_delegations_depth_check;
ALTER TABLE agent_delegations
    ADD CONSTRAINT agent_delegations_depth_check CHECK (depth >= 1 AND depth <= 8);

ALTER TABLE agent_messages
    ALTER COLUMN max_attempts SET DEFAULT 5;
UPDATE agent_messages SET max_attempts = 5 WHERE max_attempts <= 0;
ALTER TABLE agent_messages
    ADD CONSTRAINT agent_messages_content_check CHECK (pg_column_size(content) <= 65536),
    ADD CONSTRAINT agent_messages_trust_classification_check CHECK (pg_column_size(trust_classification) <= 16384),
    ADD CONSTRAINT agent_messages_max_attempts_check CHECK (max_attempts BETWEEN 1 AND 10);
