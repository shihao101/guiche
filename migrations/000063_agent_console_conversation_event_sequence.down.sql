DROP INDEX IF EXISTS uq_control_turn_events_conversation_sequence;
ALTER TABLE control_turn_events
    DROP CONSTRAINT IF EXISTS chk_control_turn_events_conversation_sequence,
    DROP COLUMN IF EXISTS conversation_sequence_no;
