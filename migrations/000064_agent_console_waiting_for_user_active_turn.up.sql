-- A Turn waiting for operator input is still active and must block a
-- second instruction in the same Conversation until it is resumed or closed.
DROP INDEX IF EXISTS idx_control_turns_active;
CREATE INDEX idx_control_turns_active
    ON control_turns(conversation_id, status)
    WHERE status IN (
        'RECEIVED',
        'UNDERSTANDING',
        'PLANNING',
        'WAITING_FOR_APPROVAL',
        'DISPATCHING',
        'RUNNING',
        'PAUSED',
        'WAITING_FOR_USER'
    );
