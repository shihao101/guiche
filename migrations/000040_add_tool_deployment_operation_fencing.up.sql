ALTER TABLE tool_deployments
    ADD COLUMN operation_generation BIGINT NOT NULL DEFAULT 0,
    ADD CONSTRAINT tool_deployments_operation_generation_nonnegative
        CHECK (operation_generation >= 0);
