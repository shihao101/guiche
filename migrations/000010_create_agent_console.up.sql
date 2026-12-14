CREATE TABLE control_conversations (
    id UUID PRIMARY KEY,
    owner_user_id UUID NOT NULL REFERENCES user_accounts(id),
    workspace_id UUID REFERENCES workspaces(id),
    project_id UUID,
    engagement_id UUID,
    title TEXT NOT NULL DEFAULT '新对话',
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'ARCHIVED', 'DELETED')),
    model_preference JSONB NOT NULL DEFAULT '{}'::jsonb,
    context_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_message_at TIMESTAMPTZ,
    FOREIGN KEY (project_id, workspace_id)
        REFERENCES projects(id, workspace_id),
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    CHECK (project_id IS NULL OR workspace_id IS NOT NULL),
    CHECK (engagement_id IS NULL OR project_id IS NOT NULL),
    UNIQUE (id, owner_user_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_control_conversations_owner_activity
    ON control_conversations(owner_user_id, last_message_at DESC);

CREATE INDEX idx_control_conversations_project
    ON control_conversations(project_id, updated_at DESC)
    WHERE project_id IS NOT NULL;

CREATE TABLE control_messages (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL REFERENCES control_conversations(id) ON DELETE CASCADE,
    role TEXT NOT NULL
        CHECK (
            role IN (
                'USER_MESSAGE',
                'ASSISTANT_MESSAGE',
                'SYSTEM_NOTICE',
                'EXECUTION_SUMMARY',
                'APPROVAL_REQUEST',
                'TOOL_RESULT_REFERENCE',
                'AGENT_RESULT_REFERENCE'
            )
        ),
    sender_user_id UUID REFERENCES user_accounts(id),
    content TEXT NOT NULL,
    content_type TEXT NOT NULL DEFAULT 'TEXT',
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (id, conversation_id),
    CHECK (role <> 'USER_MESSAGE' OR sender_user_id IS NOT NULL)
);

CREATE INDEX idx_control_messages_conversation_time
    ON control_messages(conversation_id, created_at, id);

CREATE TABLE control_turns (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL,
    source_message_id UUID NOT NULL,
    initiating_user_id UUID NOT NULL REFERENCES user_accounts(id),
    source_type TEXT NOT NULL
        CHECK (source_type = 'HUMAN_MESSAGE'),
    project_id UUID,
    engagement_id UUID,
    status TEXT NOT NULL
        CHECK (
            status IN (
                'RECEIVED',
                'UNDERSTANDING',
                'PLANNING',
                'WAITING_FOR_APPROVAL',
                'DISPATCHING',
                'RUNNING',
                'PAUSED',
                'WAITING_FOR_USER',
                'COMPLETED',
                'FAILED',
                'CANCELLED'
            )
        ),
    instruction_summary TEXT NOT NULL DEFAULT '',
    plan_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (conversation_id)
        REFERENCES control_conversations(id) ON DELETE CASCADE,
    FOREIGN KEY (project_id)
        REFERENCES projects(id),
    FOREIGN KEY (conversation_id, project_id)
        REFERENCES control_conversations(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (source_message_id, conversation_id)
        REFERENCES control_messages(id, conversation_id),
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    UNIQUE (source_message_id),
    UNIQUE (id, conversation_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_control_turns_conversation_time
    ON control_turns(conversation_id, created_at DESC);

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

-- This trigger makes HUMAN_MESSAGE a database-enforced provenance rule,
-- not a frontend convention or an Agent-provided field.
CREATE FUNCTION enforce_human_control_turn_source()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    message_role TEXT;
    message_sender UUID;
    conversation_owner UUID;
    conversation_status TEXT;
    conversation_project_id UUID;
BEGIN
    IF NEW.source_type <> 'HUMAN_MESSAGE' THEN
        RAISE EXCEPTION 'control turns must be triggered by HUMAN_MESSAGE'
            USING ERRCODE = 'check_violation';
    END IF;

    SELECT role, sender_user_id
      INTO message_role, message_sender
      FROM control_messages
     WHERE id = NEW.source_message_id
       AND conversation_id = NEW.conversation_id
     FOR KEY SHARE;

    IF NOT FOUND OR message_role <> 'USER_MESSAGE'
       OR message_sender IS DISTINCT FROM NEW.initiating_user_id THEN
        RAISE EXCEPTION 'control turn source must be a user message from the initiating user'
            USING ERRCODE = 'check_violation';
    END IF;

    SELECT owner_user_id, status, project_id
      INTO conversation_owner, conversation_status, conversation_project_id
      FROM control_conversations
     WHERE id = NEW.conversation_id
     FOR KEY SHARE;

    IF NOT FOUND OR conversation_owner <> NEW.initiating_user_id
       OR conversation_status <> 'ACTIVE'
       OR conversation_project_id IS DISTINCT FROM NEW.project_id THEN
        RAISE EXCEPTION 'initiating user does not own an active conversation'
            USING ERRCODE = 'check_violation';
    END IF;

    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_control_turn_human_source
BEFORE INSERT ON control_turns
FOR EACH ROW
EXECUTE FUNCTION enforce_human_control_turn_source();

CREATE TABLE control_agent_dispatches (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL,
    command_turn_id UUID NOT NULL,
    project_id UUID NOT NULL,
    agent_execution_id UUID NOT NULL,
    parent_dispatch_id UUID,
    agent_type TEXT NOT NULL,
    agent_name TEXT NOT NULL,
    assigned_objective TEXT NOT NULL,
    status TEXT NOT NULL
        CHECK (
            status IN (
                'CREATED',
                'QUEUED',
                'RUNNING',
                'COMPLETED',
                'FAILED',
                'CANCELLED'
            )
        ),
    started_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (command_turn_id, conversation_id)
        REFERENCES control_turns(id, conversation_id) ON DELETE CASCADE,
    FOREIGN KEY (command_turn_id, project_id)
        REFERENCES control_turns(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (agent_execution_id, project_id)
        REFERENCES agent_runs(id, project_id),
    FOREIGN KEY (parent_dispatch_id, command_turn_id)
        REFERENCES control_agent_dispatches(id, command_turn_id),
    UNIQUE (id, command_turn_id)
);

CREATE INDEX idx_control_dispatch_turn
    ON control_agent_dispatches(command_turn_id, created_at);

CREATE TABLE control_turn_events (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL,
    command_turn_id UUID NOT NULL,
    event_type TEXT NOT NULL,
    sequence_no BIGINT NOT NULL CHECK (sequence_no > 0),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    occurred_at TIMESTAMPTZ NOT NULL,
    persisted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (command_turn_id, conversation_id)
        REFERENCES control_turns(id, conversation_id) ON DELETE CASCADE,
    UNIQUE (command_turn_id, sequence_no),
    UNIQUE (id, conversation_id)
);

CREATE INDEX idx_control_turn_events_replay
    ON control_turn_events(command_turn_id, sequence_no);

CREATE TABLE control_attachments (
    id UUID PRIMARY KEY,
    conversation_id UUID NOT NULL,
    message_id UUID NOT NULL,
    storage_reference TEXT NOT NULL,
    file_name TEXT NOT NULL,
    file_type TEXT NOT NULL,
    file_size BIGINT NOT NULL CHECK (file_size >= 0),
    content_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (message_id, conversation_id)
        REFERENCES control_messages(id, conversation_id) ON DELETE CASCADE,
    UNIQUE (id, conversation_id)
);

CREATE INDEX idx_control_attachments_message
    ON control_attachments(message_id);
