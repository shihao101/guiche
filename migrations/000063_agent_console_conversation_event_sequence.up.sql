-- Give every event in a Conversation one monotonic replay cursor while
-- retaining sequence_no as the per-Turn ordering key.
ALTER TABLE control_turn_events
    ADD COLUMN conversation_sequence_no BIGINT;

WITH ordered_events AS (
    SELECT id,
           ROW_NUMBER() OVER (
               PARTITION BY conversation_id
               ORDER BY occurred_at, persisted_at, id
           ) AS conversation_sequence
    FROM control_turn_events
)
UPDATE control_turn_events event
SET conversation_sequence_no = ordered_events.conversation_sequence
FROM ordered_events
WHERE event.id = ordered_events.id;

ALTER TABLE control_turn_events
    ALTER COLUMN conversation_sequence_no SET NOT NULL,
    ADD CONSTRAINT chk_control_turn_events_conversation_sequence
        CHECK (conversation_sequence_no > 0);

CREATE UNIQUE INDEX uq_control_turn_events_conversation_sequence
    ON control_turn_events(conversation_id, conversation_sequence_no);
