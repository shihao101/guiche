-- Conversation-wide event sequencing was introduced by migration 000023.
-- Keep this later migration safe for databases that already have that schema,
-- while backfilling only installations where the column was not populated.
ALTER TABLE control_turn_events
    ADD COLUMN IF NOT EXISTS conversation_sequence_no BIGINT;

WITH existing_max AS (
    SELECT conversation_id, COALESCE(MAX(conversation_sequence_no), 0) AS max_sequence
    FROM control_turn_events
    GROUP BY conversation_id
),
ordered_events AS (
    SELECT event.id,
           COALESCE(existing_max.max_sequence, 0) +
           ROW_NUMBER() OVER (
               PARTITION BY event.conversation_id
               ORDER BY event.occurred_at, event.persisted_at, event.id
           ) AS conversation_sequence
    FROM control_turn_events event
    LEFT JOIN existing_max USING (conversation_id)
    WHERE event.conversation_sequence_no IS NULL
)
UPDATE control_turn_events event
SET conversation_sequence_no = ordered_events.conversation_sequence
FROM ordered_events
WHERE event.id = ordered_events.id
  AND event.conversation_sequence_no IS NULL;

ALTER TABLE control_turn_events
    ALTER COLUMN conversation_sequence_no SET NOT NULL;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_constraint
        WHERE conrelid = 'control_turn_events'::regclass
          AND conname = 'chk_control_turn_events_conversation_sequence'
    ) THEN
        ALTER TABLE control_turn_events
            ADD CONSTRAINT chk_control_turn_events_conversation_sequence
            CHECK (conversation_sequence_no > 0);
    END IF;
END
$$;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM pg_index idx
        JOIN pg_class tbl ON tbl.oid = idx.indrelid
        JOIN pg_attribute conv ON conv.attrelid = tbl.oid
        JOIN pg_attribute seq ON seq.attrelid = tbl.oid
        WHERE tbl.oid = 'control_turn_events'::regclass
          AND idx.indisunique
          AND idx.indnatts = 2
          AND idx.indkey[0] = conv.attnum
          AND idx.indkey[1] = seq.attnum
          AND conv.attname = 'conversation_id'
          AND seq.attname = 'conversation_sequence_no'
    ) THEN
        CREATE UNIQUE INDEX uq_control_turn_events_conversation_sequence
            ON control_turn_events(conversation_id, conversation_sequence_no);
    END IF;
END
$$;
