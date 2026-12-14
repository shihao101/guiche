INSERT INTO tools (id, tool_key, name, description, category, enabled)
SELECT gen_random_uuid(), seed.tool_key, seed.name, seed.description, seed.category, TRUE
FROM (VALUES
('builtin.web.passive_metadata', 'Web 被动元数据读取', 'HTTPS 单次 GET 读取首页响应头和有限页面元数据', 'WEB'),
('builtin.api.schema_review', 'API Schema 静态审查', '分析用户上传的 OpenAPI/Swagger Schema，不向 API 发起探测', 'API'),
('builtin.cloud.configuration_review', '云配置静态审查', '分析用户提供的云配置 JSON 和策略文档', 'CLOUD'),
('builtin.mobile.static_review', '移动 APP 静态结构审查', '分析上传的 APK/IPA 文件结构和静态元数据', 'MOBILE_APP'),
('builtin.mini_program.static_review', '小程序静态结构审查', '分析上传的小程序包和配置文件', 'MINI_PROGRAM'),
('builtin.llm.application_review', 'LLM 应用配置审查', '分析上传的 LLM 应用配置、系统提示和工具清单', 'LLM'),
('builtin.evidence.analysis', '证据静态分析', '对任务授权提供的 Evidence 进行结构化分析', 'GENERAL'),
('builtin.coverage.review', '测试覆盖审查', '读取当前 Engagement 覆盖矩阵并识别未覆盖项', 'GENERAL'),
('builtin.report.draft', '报告草稿整理', '将已验证事实整理为报告草稿，不改变漏洞确认状态', 'GENERAL')
) AS seed(tool_key, name, description, category)
ON CONFLICT (tool_key) DO UPDATE
SET name = EXCLUDED.name,
    description = EXCLUDED.description,
    category = EXCLUDED.category,
    enabled = TRUE,
    updated_at = NOW();

INSERT INTO tool_versions (
    id, tool_id, version, image_reference, image_digest,
    input_schema, output_schema, effect_class, risk_class,
    max_duration_seconds, max_output_bytes, resource_profile, status
)
SELECT gen_random_uuid(), tool.id, '1.0.0', 'builtin://guiche-core', 'sha256:8d8a8c2e5b1d607ca744d58fce2f6c4e6a9f3dd02b29f4cc35a8c6f7d8e9a0b1',
       '{"type":"object"}'::jsonb, '{"type":"object"}'::jsonb,
       'READ_ONLY', 'R0', 15, 262144,
       '{"cpu_millis":1000,"memory_bytes":67108864,"concurrency":1}'::jsonb,
       'ACTIVE'
FROM tools tool
WHERE tool.tool_key IN ('builtin.web.passive_metadata','builtin.api.schema_review','builtin.cloud.configuration_review','builtin.mobile.static_review','builtin.mini_program.static_review','builtin.llm.application_review','builtin.evidence.analysis','builtin.coverage.review','builtin.report.draft')
  AND NOT EXISTS (
      SELECT 1 FROM tool_versions version
      WHERE version.tool_id = tool.id AND version.version = '1.0.0'
  );

INSERT INTO capability_tools (capability_id, tool_version_id, mapping_type)
SELECT capability.id, version.id, 'IMPLEMENTATION'
FROM capabilities capability
JOIN tools tool ON tool.tool_key = CASE capability.capability_key
    WHEN 'web.passive_surface_review' THEN 'builtin.web.passive_metadata'
    WHEN 'api.schema_review' THEN 'builtin.api.schema_review'
    WHEN 'cloud.configuration_review' THEN 'builtin.cloud.configuration_review'
    WHEN 'mobile.app_structure_review' THEN 'builtin.mobile.static_review'
    WHEN 'mini_program.surface_review' THEN 'builtin.mini_program.static_review'
    WHEN 'llm.application_surface_review' THEN 'builtin.llm.application_review'
    WHEN 'evidence.analysis' THEN 'builtin.evidence.analysis'
    WHEN 'coverage.review' THEN 'builtin.coverage.review'
    WHEN 'report.generation' THEN 'builtin.report.draft'
END
JOIN tool_versions version ON version.tool_id = tool.id AND version.version = '1.0.0'
WHERE capability.capability_key IN (
    'web.passive_surface_review','api.schema_review','cloud.configuration_review',
    'mobile.app_structure_review','mini_program.surface_review','llm.application_surface_review',
    'evidence.analysis','coverage.review','report.generation'
)
ON CONFLICT DO NOTHING;
