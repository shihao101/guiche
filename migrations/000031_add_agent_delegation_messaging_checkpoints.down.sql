DROP TRIGGER IF EXISTS trg_agent_delegations_immutable_ancestry ON agent_delegations;
DROP FUNCTION IF EXISTS prevent_agent_delegation_reparent();
DROP TRIGGER IF EXISTS trg_agent_messages_immutable_content ON agent_messages;
DROP FUNCTION IF EXISTS prevent_agent_message_content_change();
DROP TRIGGER IF EXISTS trg_agent_checkpoints_immutable ON agent_checkpoints;
DROP FUNCTION IF EXISTS prevent_agent_checkpoint_update();

DROP TABLE IF EXISTS agent_checkpoints;
DROP TABLE IF EXISTS agent_messages;
DROP TABLE IF EXISTS agent_delegations;

ALTER TABLE agent_runs DROP CONSTRAINT IF EXISTS uq_agent_runs_runtime_scope;
ALTER TABLE tasks DROP CONSTRAINT IF EXISTS uq_tasks_runtime_scope;
DROP INDEX IF EXISTS idx_agent_runs_parent;
