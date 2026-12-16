DROP TRIGGER IF EXISTS trg_control_turn_event_conversation_sequence ON control_turn_events;
DROP FUNCTION IF EXISTS assign_control_turn_conversation_sequence();
DROP INDEX IF EXISTS idx_control_turn_events_conversation_replay;
ALTER TABLE control_turn_events
    DROP CONSTRAINT IF EXISTS uq_control_turn_events_conversation_sequence;
ALTER TABLE control_turn_events
    DROP COLUMN IF EXISTS conversation_sequence_no;
