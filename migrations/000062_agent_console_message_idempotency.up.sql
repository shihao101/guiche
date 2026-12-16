-- A human request key is unique within its conversation and sender.
-- Empty keys remain supported for clients that do not opt into retries.
CREATE UNIQUE INDEX uq_control_messages_human_idempotency
    ON control_messages (
        conversation_id,
        sender_user_id,
        (metadata->>'idempotency_key')
    )
    WHERE role = 'USER_MESSAGE'
      AND sender_user_id IS NOT NULL
      AND NULLIF(metadata->>'idempotency_key', '') IS NOT NULL;
