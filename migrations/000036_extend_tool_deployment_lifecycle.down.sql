UPDATE tool_deployments SET status='FAILED',last_error='deployment state normalized during migration rollback',updated_at=NOW()
WHERE status IN ('UNINSTALLING','UNINSTALLED');

UPDATE tool_deployment_events
SET event_type='INSTALL_FAILED',status='FAILED',
    details=details || jsonb_build_object('rollback_normalized',true)
WHERE event_type IN ('UNINSTALL_REQUESTED','UNINSTALL_SUCCEEDED','UNINSTALL_FAILED')
   OR status IN ('UNINSTALLING','UNINSTALLED');

ALTER TABLE tool_deployments
    DROP CONSTRAINT tool_deployments_status_check,
    ADD CONSTRAINT tool_deployments_status_check
        CHECK (status IN ('INSTALLING', 'INSTALLED', 'FAILED'));

ALTER TABLE tool_deployment_events
    DROP CONSTRAINT tool_deployment_events_event_type_check,
    ADD CONSTRAINT tool_deployment_events_event_type_check
        CHECK (event_type IN ('INSTALL_REQUESTED', 'INSTALL_SUCCEEDED', 'INSTALL_FAILED')),
    DROP CONSTRAINT tool_deployment_events_status_check,
    ADD CONSTRAINT tool_deployment_events_status_check
        CHECK (status IN ('INSTALLING', 'INSTALLED', 'FAILED'));
