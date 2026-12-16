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
        'PAUSED'
    );
