ALTER TABLE model_usage
    ADD COLUMN runtime_run_id UUID,
    ADD COLUMN runtime_turn_id UUID,
    ADD COLUMN task_id UUID,
    ADD COLUMN agent_run_id UUID,
    ADD CONSTRAINT fk_model_usage_runtime_run
        FOREIGN KEY (runtime_run_id, project_id)
        REFERENCES runtime_runs(id, project_id) ON DELETE CASCADE,
    ADD CONSTRAINT fk_model_usage_runtime_turn
        FOREIGN KEY (runtime_turn_id, runtime_run_id, project_id)
        REFERENCES runtime_turns(id, runtime_run_id, project_id),
    ADD CONSTRAINT fk_model_usage_runtime_task
        FOREIGN KEY (task_id, project_id)
        REFERENCES tasks(id, project_id),
    ADD CONSTRAINT fk_model_usage_agent_run
        FOREIGN KEY (agent_run_id, project_id)
        REFERENCES agent_runs(id, project_id);
