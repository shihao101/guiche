UPDATE tool_deployments
SET status = 'FAILED',
    last_error = CASE WHEN last_error = '' THEN 'healthcheck interrupted by schema rollback' ELSE last_error END,
    updated_at = NOW()
WHERE status = 'HEALTHCHECKING';

UPDATE tool_deployment_events
SET event_type = CASE
        WHEN event_type = 'HEALTHCHECK_REQUESTED' THEN 'INSTALL_REQUESTED'
        WHEN event_type = 'HEALTHCHECK_SUCCEEDED' THEN 'INSTALL_SUCCEEDED'
        WHEN event_type = 'HEALTHCHECK_FAILED' THEN 'INSTALL_FAILED'
        ELSE event_type
    END,
    status = CASE
        WHEN event_type = 'HEALTHCHECK_REQUESTED' THEN 'INSTALLING'
        WHEN event_type = 'HEALTHCHECK_SUCCEEDED' THEN 'INSTALLED'
        WHEN event_type = 'HEALTHCHECK_FAILED' THEN 'FAILED'
        ELSE status
    END
WHERE event_type IN ('HEALTHCHECK_REQUESTED', 'HEALTHCHECK_SUCCEEDED', 'HEALTHCHECK_FAILED');

ALTER TABLE tool_deployments
    DROP CONSTRAINT tool_deployments_status_check,
    ADD CONSTRAINT tool_deployments_status_check
        CHECK (status IN ('INSTALLING', 'INSTALLED', 'FAILED', 'UNINSTALLING', 'UNINSTALLED'));

ALTER TABLE tool_deployment_events
    DROP CONSTRAINT tool_deployment_events_event_type_check,
    ADD CONSTRAINT tool_deployment_events_event_type_check
        CHECK (event_type IN (
            'INSTALL_REQUESTED', 'INSTALL_SUCCEEDED', 'INSTALL_FAILED',
            'UNINSTALL_REQUESTED', 'UNINSTALL_SUCCEEDED', 'UNINSTALL_FAILED'
        )),
    DROP CONSTRAINT tool_deployment_events_status_check,
    ADD CONSTRAINT tool_deployment_events_status_check
        CHECK (status IN ('INSTALLING', 'INSTALLED', 'FAILED', 'UNINSTALLING', 'UNINSTALLED'));
