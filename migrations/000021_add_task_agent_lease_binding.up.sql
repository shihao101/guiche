ALTER TABLE task_leases
    ADD COLUMN agent_run_id UUID,
    ADD CONSTRAINT fk_task_leases_agent_run
        FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id);

CREATE INDEX idx_task_leases_agent_run
    ON task_leases(agent_run_id)
    WHERE agent_run_id IS NOT NULL;
