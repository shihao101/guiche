ALTER TABLE tool_deployments
    DROP CONSTRAINT tool_deployments_status_check,
    ADD CONSTRAINT tool_deployments_status_check
        CHECK (status IN (
            'INSTALLING', 'INSTALLED', 'FAILED',
            'UNINSTALLING', 'UNINSTALLED', 'HEALTHCHECKING'
        ));

ALTER TABLE tool_deployment_events
    DROP CONSTRAINT tool_deployment_events_event_type_check,
    ADD CONSTRAINT tool_deployment_events_event_type_check
        CHECK (event_type IN (
            'INSTALL_REQUESTED', 'INSTALL_SUCCEEDED', 'INSTALL_FAILED',
            'UNINSTALL_REQUESTED', 'UNINSTALL_SUCCEEDED', 'UNINSTALL_FAILED',
            'HEALTHCHECK_REQUESTED', 'HEALTHCHECK_SUCCEEDED', 'HEALTHCHECK_FAILED'
        )),
    DROP CONSTRAINT tool_deployment_events_status_check,
    ADD CONSTRAINT tool_deployment_events_status_check
        CHECK (status IN (
            'INSTALLING', 'INSTALLED', 'FAILED',
            'UNINSTALLING', 'UNINSTALLED', 'HEALTHCHECKING'
        ));
