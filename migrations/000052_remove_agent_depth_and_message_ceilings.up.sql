-- Remove legacy fixed Agent delegation depth and mailbox payload/retry ceilings.
-- Zero max_attempts means unlimited delivery attempts; positive values remain
-- available for an explicit future policy/configuration.
ALTER TABLE agent_delegations
    DROP CONSTRAINT IF EXISTS agent_delegations_depth_check;
ALTER TABLE agent_delegations
    ADD CONSTRAINT agent_delegations_depth_check CHECK (depth >= 1);

ALTER TABLE agent_messages
    DROP CONSTRAINT IF EXISTS agent_messages_content_check,
    DROP CONSTRAINT IF EXISTS agent_messages_trust_classification_check,
    DROP CONSTRAINT IF EXISTS agent_messages_max_attempts_check;
ALTER TABLE agent_messages
    ALTER COLUMN max_attempts SET DEFAULT 0;
UPDATE agent_messages SET max_attempts = 0;
