ALTER TABLE tool_deployments
    DROP CONSTRAINT tool_deployments_operation_generation_nonnegative,
    DROP COLUMN operation_generation;
