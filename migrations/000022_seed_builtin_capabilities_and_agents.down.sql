DELETE FROM agent_profiles
WHERE name IN (
 'WEB_SECURITY_SPECIALIST','API_SECURITY_SPECIALIST','CLOUD_SECURITY_SPECIALIST',
 'MOBILE_APP_SECURITY_SPECIALIST','MINI_PROGRAM_SECURITY_SPECIALIST',
 'LLM_SECURITY_SPECIALIST','GENERAL_EVIDENCE_ANALYST'
);
DELETE FROM capability_tools
WHERE capability_id IN (
 SELECT id FROM capabilities WHERE capability_key IN (
  'web.passive_surface_review','api.schema_review','cloud.configuration_review',
  'mobile.app_structure_review','mini_program.surface_review','llm.application_surface_review',
  'evidence.analysis','coverage.review','report.generation'
 )
);
DELETE FROM capabilities
WHERE capability_key IN (
 'web.passive_surface_review','api.schema_review','cloud.configuration_review',
 'mobile.app_structure_review','mini_program.surface_review','llm.application_surface_review',
 'evidence.analysis','coverage.review','report.generation'
);
