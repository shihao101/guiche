DROP TRIGGER IF EXISTS trg_control_conversation_event_sequence ON control_turn_events;
DROP FUNCTION IF EXISTS assign_control_conversation_event_sequence();
DROP INDEX IF EXISTS idx_control_turn_events_conversation_sequence;
ALTER TABLE control_turn_events
    DROP COLUMN IF EXISTS conversation_sequence_no;
DROP TABLE IF EXISTS control_conversation_event_counters;
