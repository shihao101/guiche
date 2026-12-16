ALTER TABLE control_turn_events
    ADD COLUMN conversation_sequence_no BIGINT;

WITH ordered_events AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY conversation_id
               ORDER BY persisted_at, occurred_at, command_turn_id, sequence_no, id
           ) AS conversation_sequence
    FROM control_turn_events
)
UPDATE control_turn_events event
SET conversation_sequence_no = ordered_events.conversation_sequence
FROM ordered_events
WHERE ordered_events.id = event.id;

ALTER TABLE control_turn_events
    ALTER COLUMN conversation_sequence_no SET NOT NULL;

ALTER TABLE control_turn_events
    ADD CONSTRAINT uq_control_turn_events_conversation_sequence
    UNIQUE (conversation_id, conversation_sequence_no);

CREATE INDEX idx_control_turn_events_conversation_replay
    ON control_turn_events(conversation_id, conversation_sequence_no);

CREATE FUNCTION assign_control_turn_conversation_sequence()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $
DECLARE
    next_sequence BIGINT;
BEGIN
    -- Serialize all event writers for one conversation. This gives the SSE
    -- replay cursor a single monotonic sequence across all Control Turns.
    PERFORM 1
    FROM control_conversations
    WHERE id = NEW.conversation_id
    FOR UPDATE;

    IF NOT FOUND THEN
        RAISE EXCEPTION 'Control Turn event conversation does not exist'
            USING ERRCODE = 'foreign_key_violation';
    END IF;

    IF NEW.conversation_sequence_no IS NULL OR NEW.conversation_sequence_no <= 0 THEN
        SELECT COALESCE(MAX(conversation_sequence_no), 0) + 1
          INTO next_sequence
          FROM control_turn_events
         WHERE conversation_id = NEW.conversation_id;
        NEW.conversation_sequence_no := next_sequence;
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_control_turn_event_conversation_sequence
BEFORE INSERT ON control_turn_events
FOR EACH ROW
EXECUTE FUNCTION assign_control_turn_conversation_sequence();
