CREATE TABLE worker_instances (
    worker_id TEXT PRIMARY KEY CHECK (length(worker_id) BETWEEN 8 AND 160),
    worker_type TEXT NOT NULL CHECK (length(worker_type) BETWEEN 2 AND 80),
    hostname TEXT NOT NULL CHECK (length(hostname) BETWEEN 1 AND 255),
    process_id INTEGER NOT NULL CHECK (process_id > 0),
    status TEXT NOT NULL CHECK (status IN (
        'STARTING','HEALTHY','RESTARTING','STOPPING','STOPPED','FAILED'
    )),
    started_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    heartbeat_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    lease_expires_at TIMESTAMPTZ NOT NULL,
    stopped_at TIMESTAMPTZ,
    restart_count INTEGER NOT NULL DEFAULT 0 CHECK (restart_count >= 0),
    last_error_code TEXT,
    last_error_summary TEXT,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    CHECK (jsonb_typeof(metadata) = 'object'),
    CHECK (pg_column_size(metadata) <= 16384)
);

CREATE INDEX idx_worker_instances_live
    ON worker_instances(status, lease_expires_at, heartbeat_at);

CREATE INDEX idx_worker_instances_type
    ON worker_instances(worker_type, status, heartbeat_at DESC);
