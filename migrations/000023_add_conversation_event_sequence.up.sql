CREATE TABLE control_conversation_event_counters (
    conversation_id UUID PRIMARY KEY
        REFERENCES control_conversations(id) ON DELETE CASCADE,
    next_sequence_no BIGINT NOT NULL CHECK (next_sequence_no > 0),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE control_turn_events
    ADD COLUMN conversation_sequence_no BIGINT;

WITH ranked_events AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY conversation_id
               ORDER BY occurred_at, persisted_at, id
           ) AS sequence_value
    FROM control_turn_events
)
UPDATE control_turn_events event
SET conversation_sequence_no = ranked_events.sequence_value
FROM ranked_events
WHERE ranked_events.id = event.id;

INSERT INTO control_conversation_event_counters (conversation_id, next_sequence_no)
SELECT conversation_id, COALESCE(MAX(conversation_sequence_no), 0) + 1
FROM control_turn_events
GROUP BY conversation_id
ON CONFLICT (conversation_id) DO UPDATE
SET next_sequence_no = EXCLUDED.next_sequence_no,
    updated_at = NOW();

ALTER TABLE control_turn_events
    ALTER COLUMN conversation_sequence_no SET NOT NULL;

CREATE UNIQUE INDEX idx_control_turn_events_conversation_sequence
    ON control_turn_events(conversation_id, conversation_sequence_no);

CREATE FUNCTION assign_control_conversation_event_sequence()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    INSERT INTO control_conversation_event_counters (
        conversation_id, next_sequence_no
    ) VALUES (NEW.conversation_id, 2)
    ON CONFLICT (conversation_id) DO UPDATE
    SET next_sequence_no = control_conversation_event_counters.next_sequence_no + 1,
        updated_at = NOW()
    RETURNING next_sequence_no - 1
    INTO NEW.conversation_sequence_no;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_control_conversation_event_sequence
BEFORE INSERT ON control_turn_events
FOR EACH ROW
EXECUTE FUNCTION assign_control_conversation_event_sequence();
