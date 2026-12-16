CREATE OR REPLACE FUNCTION prevent_agent_delegation_reparent()
RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
    resumed_agent RECORD;
BEGIN
    IF NEW.runtime_run_id IS DISTINCT FROM OLD.runtime_run_id
       OR NEW.project_id IS DISTINCT FROM OLD.project_id
       OR NEW.parent_agent_run_id IS DISTINCT FROM OLD.parent_agent_run_id
       OR NEW.parent_task_id IS DISTINCT FROM OLD.parent_task_id
       OR NEW.parent_delegation_id IS DISTINCT FROM OLD.parent_delegation_id
       OR NEW.delegation_key IS DISTINCT FROM OLD.delegation_key
       OR NEW.depth IS DISTINCT FROM OLD.depth
       OR (OLD.child_task_id IS NOT NULL AND NEW.child_task_id IS DISTINCT FROM OLD.child_task_id)
    THEN
        RAISE EXCEPTION 'agent delegation ancestry is immutable';
    END IF;

    -- The child pointer may advance only when the same delegated Task resumes
    -- directly from the currently recorded Agent Run. This preserves ancestry
    -- while making the latest execution discoverable without rewriting history.
    IF OLD.child_agent_run_id IS NOT NULL
       AND NEW.child_agent_run_id IS DISTINCT FROM OLD.child_agent_run_id
    THEN
        SELECT id,task_id,resumes_agent_run_id,project_id,runtime_run_id
        INTO resumed_agent
        FROM agent_runs
        WHERE id=NEW.child_agent_run_id;
        IF NOT FOUND
           OR resumed_agent.task_id IS DISTINCT FROM OLD.child_task_id
           OR resumed_agent.resumes_agent_run_id IS DISTINCT FROM OLD.child_agent_run_id
           OR resumed_agent.project_id IS DISTINCT FROM OLD.project_id
           OR resumed_agent.runtime_run_id IS DISTINCT FROM OLD.runtime_run_id
        THEN
            RAISE EXCEPTION 'agent delegation child Agent Run may only advance to a direct resume of its current execution';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
