CREATE TABLE memory_relationship_edges (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    source_memory_id UUID NOT NULL,
    target_memory_id UUID NOT NULL,
    relationship_type TEXT NOT NULL CHECK (relationship_type IN ('RELATED_TO','SUPERSEDES','CONTRADICTS','DERIVED_FROM','DUPLICATES')),
    reason TEXT NOT NULL CHECK (length(trim(reason)) > 0),
    status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE','REMOVED')),
    created_by UUID NOT NULL REFERENCES user_accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID REFERENCES user_accounts(id),
    change_reason TEXT,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT memory_relationship_edges_source_project_fk
        FOREIGN KEY (source_memory_id, project_id)
        REFERENCES memory_records(id, project_id) ON DELETE CASCADE,
    CONSTRAINT memory_relationship_edges_target_project_fk
        FOREIGN KEY (target_memory_id, project_id)
        REFERENCES memory_records(id, project_id) ON DELETE CASCADE,
    CONSTRAINT memory_relationship_edges_not_self CHECK (source_memory_id <> target_memory_id),
    UNIQUE(project_id,source_memory_id,target_memory_id,relationship_type)
);

CREATE INDEX idx_memory_relationship_edges_source
    ON memory_relationship_edges(project_id,source_memory_id,status);
CREATE INDEX idx_memory_relationship_edges_target
    ON memory_relationship_edges(project_id,target_memory_id,status);
