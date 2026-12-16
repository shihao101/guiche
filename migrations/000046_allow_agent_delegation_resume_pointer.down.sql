CREATE OR REPLACE FUNCTION prevent_agent_delegation_reparent()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.runtime_run_id IS DISTINCT FROM OLD.runtime_run_id
       OR NEW.project_id IS DISTINCT FROM OLD.project_id
       OR NEW.parent_agent_run_id IS DISTINCT FROM OLD.parent_agent_run_id
       OR NEW.parent_task_id IS DISTINCT FROM OLD.parent_task_id
       OR NEW.parent_delegation_id IS DISTINCT FROM OLD.parent_delegation_id
       OR NEW.delegation_key IS DISTINCT FROM OLD.delegation_key
       OR NEW.depth IS DISTINCT FROM OLD.depth
       OR (OLD.child_task_id IS NOT NULL AND NEW.child_task_id IS DISTINCT FROM OLD.child_task_id)
       OR (OLD.child_agent_run_id IS NOT NULL AND NEW.child_agent_run_id IS DISTINCT FROM OLD.child_agent_run_id)
    THEN
        RAISE EXCEPTION 'agent delegation ancestry is immutable';
    END IF;
    RETURN NEW;
END;
$$;
