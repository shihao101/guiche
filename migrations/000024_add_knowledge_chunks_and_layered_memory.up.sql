ALTER TABLE knowledge_sources
    DROP CONSTRAINT IF EXISTS knowledge_sources_trust_level_check,
    ADD COLUMN scope_type TEXT NOT NULL DEFAULT 'GLOBAL'
        CHECK (scope_type IN ('GLOBAL', 'USER', 'PROJECT')),
    ADD COLUMN owner_user_id UUID REFERENCES user_accounts(id),
    ADD COLUMN project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    ADD COLUMN source_version TEXT NOT NULL DEFAULT '1',
    ADD COLUMN content_hash TEXT NOT NULL DEFAULT '',
    ADD CONSTRAINT chk_knowledge_source_scope
        CHECK (
            (scope_type = 'GLOBAL' AND owner_user_id IS NULL AND project_id IS NULL)
            OR (scope_type = 'USER' AND owner_user_id IS NOT NULL AND project_id IS NULL)
            OR (scope_type = 'PROJECT' AND owner_user_id IS NOT NULL AND project_id IS NOT NULL)
        ),
    ADD CONSTRAINT chk_knowledge_source_trust
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5'));

ALTER TABLE knowledge_documents
    DROP CONSTRAINT IF EXISTS knowledge_documents_trust_level_check,
    ADD COLUMN project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    ADD COLUMN source_version TEXT NOT NULL DEFAULT '1',
    ADD COLUMN language TEXT NOT NULL DEFAULT 'und',
    ADD CONSTRAINT chk_knowledge_document_trust
        CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5'));

ALTER TABLE knowledge_sources
    ADD CONSTRAINT uq_knowledge_sources_id_project UNIQUE (id, project_id);
ALTER TABLE knowledge_documents
    ADD CONSTRAINT fk_knowledge_documents_source_scope
        FOREIGN KEY (source_id, project_id)
        REFERENCES knowledge_sources(id, project_id) ON DELETE CASCADE,
    ADD CONSTRAINT uq_knowledge_documents_id_project UNIQUE (id, project_id);

CREATE TABLE knowledge_source_versions (
    id UUID PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
    version TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    status TEXT NOT NULL CHECK (status IN ('CURRENT', 'SUPERSEDED', 'EXPIRED', 'REVOKED')),
    imported_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (source_id, version),
    UNIQUE (source_id, content_hash),
    UNIQUE (id, source_id)
);

CREATE TABLE knowledge_chunks (
    id UUID PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
    document_id UUID NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
    source_version_id UUID,
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    chunk_index INTEGER NOT NULL CHECK (chunk_index >= 0),
    heading_path TEXT NOT NULL DEFAULT '',
    content TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    token_estimate INTEGER NOT NULL DEFAULT 0 CHECK (token_estimate >= 0),
    location JSONB NOT NULL DEFAULT '{}'::jsonb,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    search_vector TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple', content)) STORED,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (source_version_id, source_id)
        REFERENCES knowledge_source_versions(id, source_id),
    FOREIGN KEY (source_id, project_id)
        REFERENCES knowledge_sources(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (document_id, project_id)
        REFERENCES knowledge_documents(id, project_id) ON DELETE CASCADE,
    UNIQUE (document_id, chunk_index),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_knowledge_chunks_search
    ON knowledge_chunks USING GIN (search_vector);
CREATE INDEX idx_knowledge_chunks_source
    ON knowledge_chunks(source_id, source_version_id, chunk_index);
CREATE INDEX idx_knowledge_chunks_project
    ON knowledge_chunks(project_id, source_id, created_at DESC);

CREATE TABLE knowledge_reviews (
    id UUID PRIMARY KEY,
    source_id UUID NOT NULL REFERENCES knowledge_sources(id) ON DELETE CASCADE,
    source_version_id UUID,
    reviewer_user_id UUID REFERENCES user_accounts(id),
    decision TEXT NOT NULL CHECK (decision IN ('APPROVED', 'REJECTED', 'NEEDS_REVIEW', 'REVOKED')),
    trust_level TEXT NOT NULL CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5')),
    reason TEXT NOT NULL,
    review_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    reviewed_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (source_version_id, source_id)
        REFERENCES knowledge_source_versions(id, source_id)
);

CREATE TABLE knowledge_references (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    engagement_id UUID,
    runtime_run_id UUID,
    task_id UUID,
    agent_run_id UUID,
    knowledge_chunk_id UUID NOT NULL REFERENCES knowledge_chunks(id),
    relevance_score NUMERIC(6,5) NOT NULL CHECK (relevance_score >= 0 AND relevance_score <= 1),
    trust_level TEXT NOT NULL CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5')),
    source_version TEXT NOT NULL,
    content_hash TEXT NOT NULL,
    citation_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    retrieved_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (engagement_id, project_id)
        REFERENCES engagements(id, project_id),
    FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id),
    FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id),
    UNIQUE (id, project_id)
);

CREATE INDEX idx_knowledge_references_task
    ON knowledge_references(project_id, task_id, retrieved_at DESC);

CREATE TABLE knowledge_relationships (
    id UUID PRIMARY KEY,
    source_document_id UUID NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
    target_document_id UUID NOT NULL REFERENCES knowledge_documents(id) ON DELETE CASCADE,
    relationship_type TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (source_document_id <> target_document_id),
    UNIQUE (source_document_id, target_document_id, relationship_type)
);

CREATE TABLE memory_records (
    id UUID PRIMARY KEY,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('TURN', 'RUN', 'TASK', 'PROJECT', 'GLOBAL')),
    scope_id UUID,
    owner_user_id UUID REFERENCES user_accounts(id),
    project_id UUID,
    runtime_run_id UUID,
    task_id UUID,
    runtime_turn_id UUID,
    memory_type TEXT NOT NULL,
    title TEXT NOT NULL,
    content TEXT NOT NULL,
    source_type TEXT NOT NULL CHECK (
        source_type IN (
            'USER_INPUT', 'DATABASE_RECORD', 'TOOL_RESULT',
            'VERIFIED_EVIDENCE', 'LLM_SUMMARY', 'KNOWLEDGE_REFERENCE',
            'SYSTEM_EVENT', 'MANUAL_CONFIRMATION'
        )
    ),
    source_reference TEXT NOT NULL DEFAULT '',
    confidence NUMERIC(5,4) NOT NULL DEFAULT 0.5 CHECK (confidence >= 0 AND confidence <= 1),
    trust_level TEXT NOT NULL CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5')),
    valid_from TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    valid_until TIMESTAMPTZ,
    status TEXT NOT NULL CHECK (
        status IN ('CANDIDATE', 'ACTIVE', 'SUPERSEDED', 'EXPIRED', 'INVALIDATED', 'ARCHIVED')
    ),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_accessed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (runtime_run_id, project_id) REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (runtime_turn_id, runtime_run_id, project_id)
        REFERENCES runtime_turns(id, runtime_run_id, project_id) ON DELETE CASCADE,
    CHECK (valid_until IS NULL OR valid_until > valid_from),
    CHECK (
        (scope_type = 'GLOBAL' AND scope_id IS NULL AND project_id IS NULL AND runtime_run_id IS NULL AND task_id IS NULL AND runtime_turn_id IS NULL)
        OR (scope_type = 'PROJECT' AND project_id IS NOT NULL AND scope_id = project_id AND runtime_run_id IS NULL AND task_id IS NULL AND runtime_turn_id IS NULL)
        OR (scope_type = 'RUN' AND project_id IS NOT NULL AND runtime_run_id IS NOT NULL AND scope_id = runtime_run_id AND task_id IS NULL AND runtime_turn_id IS NULL)
        OR (scope_type = 'TASK' AND project_id IS NOT NULL AND runtime_run_id IS NOT NULL AND task_id IS NOT NULL AND scope_id = task_id AND runtime_turn_id IS NULL)
        OR (scope_type = 'TURN' AND project_id IS NOT NULL AND runtime_run_id IS NOT NULL AND runtime_turn_id IS NOT NULL AND scope_id = runtime_turn_id)
    ),
    UNIQUE (id, project_id)
);

ALTER TABLE memory_records
    ADD COLUMN search_vector TSVECTOR
        GENERATED ALWAYS AS (to_tsvector('simple', title || ' ' || content)) STORED;

CREATE INDEX idx_memory_search
    ON memory_records USING GIN (search_vector);
CREATE INDEX idx_memory_scope_status
    ON memory_records(scope_type, scope_id, status, updated_at DESC);
CREATE INDEX idx_memory_project_retrieval
    ON memory_records(project_id, status, trust_level, updated_at DESC)
    WHERE project_id IS NOT NULL;
CREATE INDEX idx_memory_run_task
    ON memory_records(runtime_run_id, task_id, runtime_turn_id)
    WHERE runtime_run_id IS NOT NULL;
CREATE INDEX idx_memory_global
    ON memory_records(status, memory_type, updated_at DESC)
    WHERE scope_type = 'GLOBAL';

CREATE TABLE memory_versions (
    id UUID PRIMARY KEY,
    memory_id UUID NOT NULL REFERENCES memory_records(id) ON DELETE CASCADE,
    version INTEGER NOT NULL CHECK (version > 0),
    content TEXT NOT NULL,
    source_type TEXT NOT NULL,
    source_reference TEXT NOT NULL DEFAULT '',
    confidence NUMERIC(5,4) NOT NULL CHECK (confidence >= 0 AND confidence <= 1),
    trust_level TEXT NOT NULL CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5')),
    change_reason TEXT NOT NULL,
    changed_by_type TEXT NOT NULL CHECK (changed_by_type IN ('USER', 'AI', 'SYSTEM')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (memory_id, version)
);

CREATE TABLE memory_candidates (
    id UUID PRIMARY KEY,
    memory_id UUID NOT NULL REFERENCES memory_records(id) ON DELETE CASCADE,
    candidate_reason TEXT NOT NULL,
    review_status TEXT NOT NULL CHECK (review_status IN ('PENDING', 'APPROVED', 'REJECTED')),
    reviewer_user_id UUID REFERENCES user_accounts(id),
    reviewed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_memory_candidates_pending
    ON memory_candidates(review_status, created_at)
    WHERE review_status = 'PENDING';

CREATE TABLE memory_relationships (
    id UUID PRIMARY KEY,
    source_memory_id UUID NOT NULL REFERENCES memory_records(id) ON DELETE CASCADE,
    target_memory_id UUID NOT NULL REFERENCES memory_records(id) ON DELETE CASCADE,
    relationship_type TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (source_memory_id <> target_memory_id),
    UNIQUE (source_memory_id, target_memory_id, relationship_type)
);

CREATE TABLE memory_access_logs (
    id UUID PRIMARY KEY,
    memory_id UUID NOT NULL REFERENCES memory_records(id) ON DELETE CASCADE,
    actor_type TEXT NOT NULL CHECK (actor_type IN ('USER', 'AGENT', 'SYSTEM')),
    actor_id UUID,
    action TEXT NOT NULL CHECK (action IN ('READ', 'WRITE', 'UPDATE', 'ARCHIVE', 'INVALIDATE')),
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    runtime_run_id UUID,
    task_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE memory_summaries (
    id UUID PRIMARY KEY,
    scope_type TEXT NOT NULL CHECK (scope_type IN ('TURN', 'RUN', 'TASK', 'PROJECT', 'GLOBAL')),
    scope_id UUID,
    project_id UUID REFERENCES projects(id) ON DELETE CASCADE,
    runtime_run_id UUID,
    task_id UUID,
    runtime_turn_id UUID,
    summary TEXT NOT NULL,
    source_memory_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    content_hash TEXT NOT NULL,
    trust_level TEXT NOT NULL CHECK (trust_level IN ('T1', 'T2', 'T3', 'T4', 'T5')),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (runtime_run_id, project_id) REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id) ON DELETE CASCADE,
    FOREIGN KEY (runtime_turn_id, runtime_run_id, project_id)
        REFERENCES runtime_turns(id, runtime_run_id, project_id) ON DELETE CASCADE,
    CHECK ((scope_type = 'GLOBAL' AND project_id IS NULL) OR (scope_type <> 'GLOBAL' AND project_id IS NOT NULL)),
    UNIQUE (scope_type, scope_id, project_id, version)
);

CREATE TABLE memory_retrieval_logs (
    id UUID PRIMARY KEY,
    project_id UUID,
    runtime_run_id UUID,
    task_id UUID,
    query_text TEXT NOT NULL,
    retrieved_memory_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    retrieval_metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE CASCADE,
    FOREIGN KEY (runtime_run_id, project_id) REFERENCES runtime_runs(id, project_id),
    FOREIGN KEY (task_id, project_id) REFERENCES tasks(id, project_id)
);
