-- Migration 000023 owns conversation_sequence_no and its original trigger.
-- Rolling back this additive constraint/index migration must not remove that
-- pre-existing column or break the older counter/trigger implementation.
ALTER TABLE control_turn_events
    DROP CONSTRAINT IF EXISTS chk_control_turn_events_conversation_sequence;

DROP INDEX IF EXISTS uq_control_turn_events_conversation_sequence;
