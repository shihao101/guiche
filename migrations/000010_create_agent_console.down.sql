-- Development and isolated test databases only.
DROP TABLE IF EXISTS control_attachments;
DROP TABLE IF EXISTS control_turn_events;
DROP TABLE IF EXISTS control_agent_dispatches;
DROP TRIGGER IF EXISTS trg_control_turn_human_source ON control_turns;
DROP FUNCTION IF EXISTS enforce_human_control_turn_source();
DROP TABLE IF EXISTS control_turns;
DROP TABLE IF EXISTS control_messages;
DROP TABLE IF EXISTS control_conversations;
