//go:build integration

package migrate

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shihao101/guiche/migrations"
)

func TestPostgres18MigrationsAndIntegrity(t *testing.T) {
	databaseURL := os.Getenv("GQ_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("GQ_TEST_DATABASE_URL is not configured")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	adminPool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatalf("connect to PostgreSQL test service: %v", err)
	}
	defer adminPool.Close()

	schema := fmt.Sprintf("gq_test_%d", time.Now().UnixNano())
	quotedSchema := pgx.Identifier{schema}.Sanitize()
	if _, err := adminPool.Exec(ctx, "CREATE SCHEMA "+quotedSchema); err != nil {
		t.Fatalf("create isolated test schema: %v", err)
	}
	defer func() {
		_, _ = adminPool.Exec(context.Background(), "DROP SCHEMA "+quotedSchema+" CASCADE")
	}()

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse PostgreSQL test URL: %v", err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatalf("create isolated PostgreSQL pool: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping isolated PostgreSQL pool: %v", err)
	}
	if err := Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("run PostgreSQL migrations: %v", err)
	}
	if err := Run(ctx, pool, migrations.Files); err != nil {
		t.Fatalf("second migration run must be idempotent: %v", err)
	}
	current, err := IsCurrent(ctx, pool, migrations.Files)
	if err != nil || !current {
		t.Fatalf("schema should be current, current=%v error=%v", current, err)
	}

	expectedMigrations, err := Load(migrations.Files)
	if err != nil {
		t.Fatalf("load expected migration set: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, "SELECT COUNT(*) FROM guiche_schema_migrations").Scan(&count); err != nil {
		t.Fatalf("read migration count: %v", err)
	}
	if count != len(expectedMigrations) {
		t.Fatalf("applied migrations = %d, want %d", count, len(expectedMigrations))
	}

	var builtInProfilesWithBudgetCeilings int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM agent_profiles profile
		WHERE profile.project_id IS NULL AND profile.is_dynamic=FALSE
		  AND EXISTS (
			SELECT 1 FROM jsonb_each_text(COALESCE(profile.budget_defaults, '{}'::jsonb)) budget
			WHERE budget.key IN (
				'max_duration_seconds','max_iterations','max_tool_calls','max_model_calls',
				'max_retries','max_concurrency','max_output_bytes','max_cpu_millis',
				'max_memory_bytes','max_disk_bytes','max_model_tokens_per_call',
				'max_plan_output_tokens','max_analysis_output_tokens'
			)
			AND budget.value::bigint <> 0
		  )
	`).Scan(&builtInProfilesWithBudgetCeilings); err != nil {
		t.Fatalf("verify built-in Agent Profiles do not impose budget ceilings: %v", err)
	}
	if builtInProfilesWithBudgetCeilings != 0 {
		t.Fatalf("built-in Agent Profiles with hidden resource ceilings=%d, want 0", builtInProfilesWithBudgetCeilings)
	}

	var pinnedBindingColumns int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*)
		FROM information_schema.columns
		WHERE table_schema=current_schema()
		  AND table_name='project_skill_bindings'
		  AND column_name IN ('skill_version_id','binding_type','bound_by')
	`).Scan(&pinnedBindingColumns); err != nil {
		t.Fatalf("inspect Project Skill binding schema: %v", err)
	}
	if pinnedBindingColumns != 3 {
		t.Fatalf("Project Skill binding columns present=%d, want 3 (version pin, binding type and actor)", pinnedBindingColumns)
	}
	var skillProfileCount int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM agent_profiles
		WHERE name IN (
			'WEB_SECURITY_SPECIALIST', 'API_SECURITY_SPECIALIST', 'CLOUD_SECURITY_SPECIALIST',
			'MOBILE_APP_SECURITY_SPECIALIST', 'MINI_PROGRAM_SECURITY_SPECIALIST',
			'LLM_SECURITY_SPECIALIST', 'GENERAL_EVIDENCE_ANALYST'
		)
		AND allowed_skills @> '["evidence-analysis"]'::jsonb
	`).Scan(&skillProfileCount); err != nil {
		t.Fatalf("verify built-in Skill allowlists: %v", err)
	}
	if skillProfileCount != 7 {
		t.Fatalf("Agent profiles with Evidence Analysis Skill = %d, want 7", skillProfileCount)
	}
	var webTCPGuidanceEnabled bool
	if err := pool.QueryRow(ctx, `
		SELECT allowed_skills @> '["web-tcp-service-fingerprint"]'::jsonb
		FROM agent_profiles WHERE name='WEB_SECURITY_SPECIALIST'
	`).Scan(&webTCPGuidanceEnabled); err != nil {
		t.Fatalf("verify Web TCP fingerprint Skill allowlist: %v", err)
	}
	if !webTCPGuidanceEnabled {
		t.Fatal("WEB_SECURITY_SPECIALIST must receive the bounded TCP fingerprint Skill")
	}

	assertFindingDeduplicationSchema(t, ctx, pool)
	assertAPISafeEndpointProbeRegistration(t, ctx, pool)
	assertWebWellKnownResourceRegistration(t, ctx, pool)
	assertWebSafeEndpointProbeRegistration(t, ctx, pool)
	assertCloudPublicResourceRegistration(t, ctx, pool)
	insertFixtureRows(t, ctx, pool)
	assertMemoryRelationshipEdgeIsolation(t, ctx, pool)
	assertWorkerInstanceLifecycleSchema(t, ctx, pool)
	assertStorageKeyIsImmutable(t, ctx, pool)
	assertCrossProjectAuthorizationScopeIsBlocked(t, ctx, pool)
	assertTurnMustHaveHumanMessageSource(t, ctx, pool)
}


func assertCloudPublicResourceRegistration(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var capabilityEnabled, profileCapability, profileSkill, mappingEnabled, methodSchemaEnabled bool
	if err := pool.QueryRow(ctx, `
		SELECT enabled,
		       input_schema->'properties'->'method'->'enum' @> '["HEAD","GET"]'::jsonb
		FROM capabilities WHERE capability_key='cloud.public_resource_probe'
	`).Scan(&capabilityEnabled, &methodSchemaEnabled); err != nil {
		t.Fatalf("read Cloud public resource capability contract: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT requested_capabilities ? 'cloud.public_resource_probe',
		       allowed_skills ? 'cloud-public-resource-probe'
		FROM agent_profiles WHERE name='CLOUD_SECURITY_SPECIALIST' AND project_id IS NULL
	`).Scan(&profileCapability, &profileSkill); err != nil {
		t.Fatalf("read Cloud specialist probe contract: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM capability_tools mapping
			JOIN capabilities capability ON capability.id=mapping.capability_id
			JOIN tool_versions version ON version.id=mapping.tool_version_id AND version.status='ACTIVE'
			JOIN tools tool ON tool.id=version.tool_id AND tool.enabled=TRUE
			WHERE capability.capability_key='cloud.public_resource_probe'
			  AND tool.tool_key='builtin.cloud.public_resource_probe'
		)
	`).Scan(&mappingEnabled); err != nil {
		t.Fatalf("read Cloud public resource tool mapping: %v", err)
	}
	if !capabilityEnabled || !methodSchemaEnabled || !profileCapability || !profileSkill || !mappingEnabled {
		t.Fatalf("Cloud public resource registration incomplete: capability=%v methods=%v profile_capability=%v profile_skill=%v mapping=%v",
			capabilityEnabled, methodSchemaEnabled, profileCapability, profileSkill, mappingEnabled)
	}
}


func assertMemoryRelationshipEdgeIsolation(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	const userID = "10000000-0000-4000-8000-000000000001"
	const projectA = "30000000-0000-4000-8000-000000000001"
	const projectB = "30000000-0000-4000-8000-000000000002"
	const sourceMemory = "81000000-0000-4000-8000-000000000001"
	const targetMemory = "81000000-0000-4000-8000-000000000002"
	const foreignMemory = "81000000-0000-4000-8000-000000000003"
	for _, fixture := range []struct{ id, projectID, title string }{
		{sourceMemory, projectA, "Project A source"},
		{targetMemory, projectA, "Project A target"},
		{foreignMemory, projectB, "Project B memory"},
	} {
		_, err := pool.Exec(ctx, `
			INSERT INTO memory_records(
				id,scope_type,scope_id,project_id,memory_type,title,content,
				source_type,trust_level,status
			) VALUES($1,'PROJECT',$2,$2,'TEST',$3,'Project-scoped test memory',
				'USER_INPUT','T2','ACTIVE')
		`, fixture.id, fixture.projectID, fixture.title)
		if err != nil {
			t.Fatalf("insert Memory relationship fixture %s: %v", fixture.id, err)
		}
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO memory_relationship_edges(
			id,project_id,source_memory_id,target_memory_id,relationship_type,reason,created_by
		) VALUES(
			'82000000-0000-4000-8000-000000000001',$1,$2,$3,'RELATED_TO',
			'Same-project relationship fixture',$4
		)
	`, projectA, sourceMemory, targetMemory, userID)
	if err != nil {
		t.Fatalf("insert same-project Memory relationship: %v", err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO memory_relationship_edges(
			id,project_id,source_memory_id,target_memory_id,relationship_type,reason,created_by
		) VALUES(
			'82000000-0000-4000-8000-000000000002',$1,$2,$3,'RELATED_TO',
			'Cross-project relationship must be rejected',$4
		)
	`, projectA, sourceMemory, foreignMemory, userID)
	if err == nil {
		t.Fatal("cross-project Memory relationship unexpectedly satisfied composite project foreign keys")
	}
	var retained int
	if err := pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM memory_relationship_edges
		WHERE project_id=$1 AND source_memory_id=$2 AND target_memory_id=$3 AND status='ACTIVE'
	`, projectA, sourceMemory, targetMemory).Scan(&retained); err != nil {
		t.Fatalf("verify same-project Memory relationship: %v", err)
	}
	if retained != 1 {
		t.Fatalf("same-project Memory relationship count=%d, want 1", retained)
	}
}


func insertFixtureRows(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	ids := map[string]string{
		"user":         "10000000-0000-4000-8000-000000000001",
		"workspace":    "20000000-0000-4000-8000-000000000001",
		"projectA":     "30000000-0000-4000-8000-000000000001",
		"projectB":     "30000000-0000-4000-8000-000000000002",
		"authA":        "40000000-0000-4000-8000-000000000001",
		"conversation": "50000000-0000-4000-8000-000000000001",
		"message":      "60000000-0000-4000-8000-000000000001",
		"turn":         "70000000-0000-4000-8000-000000000001",
	}

	_, err := pool.Exec(ctx,
		"INSERT INTO user_accounts(id, username, password_hash) VALUES ($1, 'integration-user', 'test-hash')",
		ids["user"])
	if err != nil {
		t.Fatalf("insert user fixture: %v", err)
	}
	_, err = pool.Exec(ctx, "INSERT INTO workspaces(id, name) VALUES ($1, 'integration-workspace')", ids["workspace"])
	if err != nil {
		t.Fatalf("insert workspace fixture: %v", err)
	}
	_, err = pool.Exec(ctx,
		"INSERT INTO projects(id, workspace_id, name, storage_key) VALUES ($1, $2, 'project-a', 'projects/a'), ($3, $2, 'project-b', 'projects/b')",
		ids["projectA"], ids["workspace"], ids["projectB"])
	if err != nil {
		t.Fatalf("insert project fixtures: %v", err)
	}
	_, err = pool.Exec(ctx,
		"INSERT INTO authorizations(id, project_id, name, authority_name, valid_from, status) VALUES ($1, $2, 'auth-a', 'test-owner', NOW(), 'ACTIVE')",
		ids["authA"], ids["projectA"])
	if err != nil {
		t.Fatalf("insert authorization fixture: %v", err)
	}
	_, err = pool.Exec(ctx,
		"INSERT INTO control_conversations(id, owner_user_id, title) VALUES ($1, $2, 'integration conversation')",
		ids["conversation"], ids["user"])
	if err != nil {
		t.Fatalf("insert conversation fixture: %v", err)
	}
}

func assertStorageKeyIsImmutable(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx, "UPDATE projects SET storage_key = 'projects/changed' WHERE name = 'project-a'")
	if err == nil {
		t.Fatal("database accepted a project storage_key change")
	}
}

func assertCrossProjectAuthorizationScopeIsBlocked(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	query := "INSERT INTO authorization_scopes(" +
		"id, project_id, authorization_id, target_type, target_value, normalized_value, scope_action" +
		") VALUES (" +
		"'80000000-0000-4000-8000-000000000001', " +
		"'30000000-0000-4000-8000-000000000002', " +
		"'40000000-0000-4000-8000-000000000001', " +
		"'DOMAIN', 'example.test', 'example.test', 'INCLUDE')"
	if _, err := pool.Exec(ctx, query); err == nil {
		t.Fatal("database accepted an authorization scope referencing another project")
	}
}

func assertTurnMustHaveHumanMessageSource(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	_, err := pool.Exec(ctx,
		"INSERT INTO control_messages(id, conversation_id, role, content) VALUES ($1, $2, 'ASSISTANT_MESSAGE', 'not a human command')",
		"60000000-0000-4000-8000-000000000001",
		"50000000-0000-4000-8000-000000000001")
	if err != nil {
		t.Fatalf("insert assistant message fixture: %v", err)
	}

	_, err = pool.Exec(ctx,
		"INSERT INTO control_turns(id, conversation_id, source_message_id, initiating_user_id, source_type, status) "+
			"VALUES ($1, $2, $3, $4, 'HUMAN_MESSAGE', 'RECEIVED')",
		"70000000-0000-4000-8000-000000000001",
		"50000000-0000-4000-8000-000000000001",
		"60000000-0000-4000-8000-000000000001",
		"10000000-0000-4000-8000-000000000001")
	if err == nil {
		t.Fatal("database accepted a command turn created from an assistant message")
	}
}


func assertWorkerInstanceLifecycleSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var exists bool
	if err := pool.QueryRow(ctx, "SELECT to_regclass('worker_instances') IS NOT NULL").Scan(&exists); err != nil || !exists {
		t.Fatalf("worker instance registry table missing, exists=%v error=%v", exists, err)
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO worker_instances(worker_id,worker_type,hostname,process_id,status,lease_expires_at)
		VALUES ('worker-instance-test','AGENT','ci-worker-a',12345,'HEALTHY',NOW()-INTERVAL '1 second')
	`)
	if err != nil { t.Fatalf("insert worker lifecycle fixture: %v", err) }
	var status string
	if err := pool.QueryRow(ctx, `
		SELECT CASE WHEN status IN ('STARTING','HEALTHY','RESTARTING') AND lease_expires_at <= NOW()
		THEN 'STALE' ELSE status END FROM worker_instances WHERE worker_id='worker-instance-test'
	`).Scan(&status); err != nil || status != "STALE" {
		t.Fatalf("expired worker instance status=%q error=%v, want STALE",status,err)
	}
	if _, err := pool.Exec(ctx, "UPDATE worker_instances SET status='STOPPED',stopped_at=NOW() WHERE worker_id='worker-instance-test'"); err != nil {
		t.Fatalf("persist graceful worker shutdown: %v",err)
	}
}

func assertFindingDeduplicationSchema(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var fingerprintColumn, uniqueIndex bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema=current_schema() AND table_name='findings'
			  AND column_name='fingerprint' AND is_nullable='NO'
		)
	`).Scan(&fingerprintColumn); err != nil {
		t.Fatalf("inspect Finding fingerprint column: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM pg_indexes
			WHERE schemaname=current_schema() AND indexname='uq_findings_engagement_fingerprint'
		)
	`).Scan(&uniqueIndex); err != nil {
		t.Fatalf("inspect Finding deduplication index: %v", err)
	}
	if !fingerprintColumn || !uniqueIndex {
		t.Fatalf("Finding deduplication schema incomplete: fingerprint=%v unique_index=%v", fingerprintColumn, uniqueIndex)
	}
}

func assertAPISafeEndpointProbeRegistration(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var capabilityEnabled, profileCapability, profileSkill, mappingEnabled, methodSchemaEnabled bool
	if err := pool.QueryRow(ctx, `
		SELECT enabled FROM capabilities WHERE capability_key='api.safe_endpoint_probe'
	`).Scan(&capabilityEnabled); err != nil {
		t.Fatalf("read API safe probe capability: %v",err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT input_schema->'properties'->'method'->'enum' @> '["GET","HEAD","OPTIONS"]'::jsonb
		FROM capabilities WHERE capability_key='api.safe_endpoint_probe'
	`).Scan(&methodSchemaEnabled); err != nil {
		t.Fatalf("read API safe probe method schema: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT requested_capabilities ? 'api.safe_endpoint_probe',
		       allowed_skills ? 'api-safe-endpoint-probe'
		FROM agent_profiles WHERE name='API_SECURITY_SPECIALIST' AND project_id IS NULL
	`).Scan(&profileCapability,&profileSkill); err != nil {
		t.Fatalf("read API specialist probe contract: %v",err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM capability_tools mapping
			JOIN capabilities capability ON capability.id=mapping.capability_id
			JOIN tool_versions version ON version.id=mapping.tool_version_id AND version.status='ACTIVE'
			JOIN tools tool ON tool.id=version.tool_id AND tool.enabled=TRUE
			WHERE capability.capability_key='api.safe_endpoint_probe'
			  AND tool.tool_key='builtin.api.safe_endpoint_probe'
		)
	`).Scan(&mappingEnabled); err != nil {
		t.Fatalf("read API safe probe tool mapping: %v",err)
	}
	if !capabilityEnabled || !methodSchemaEnabled || !profileCapability || !profileSkill || !mappingEnabled {
		t.Fatalf("API safe probe registration incomplete: capability=%v methods=%v profile_capability=%v profile_skill=%v mapping=%v",
			capabilityEnabled,methodSchemaEnabled,profileCapability,profileSkill,mappingEnabled)
	}
}

func assertWebWellKnownResourceRegistration(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var capabilityEnabled, profileCapability, profileSkill, mappingEnabled bool
	if err := pool.QueryRow(ctx, `
		SELECT enabled FROM capabilities WHERE capability_key='web.well_known_resource_review'
	`).Scan(&capabilityEnabled); err != nil {
		t.Fatalf("read Web well-known resource capability: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT requested_capabilities ? 'web.well_known_resource_review',
		       allowed_skills ? 'web-well-known-resource-review'
		FROM agent_profiles WHERE name='WEB_SECURITY_SPECIALIST' AND project_id IS NULL
	`).Scan(&profileCapability, &profileSkill); err != nil {
		t.Fatalf("read Web specialist well-known resource contract: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM capability_tools mapping
			JOIN capabilities capability ON capability.id=mapping.capability_id
			JOIN tool_versions version ON version.id=mapping.tool_version_id AND version.status='ACTIVE'
			JOIN tools tool ON tool.id=version.tool_id AND tool.enabled=TRUE
			WHERE capability.capability_key='web.well_known_resource_review'
			  AND tool.tool_key='builtin.web.well_known_resource_review'
		)
	`).Scan(&mappingEnabled); err != nil {
		t.Fatalf("read Web well-known resource tool mapping: %v", err)
	}
	if !capabilityEnabled || !profileCapability || !profileSkill || !mappingEnabled {
		t.Fatalf("Web well-known resource registration incomplete: capability=%v profile_capability=%v profile_skill=%v mapping=%v",
			capabilityEnabled, profileCapability, profileSkill, mappingEnabled)
	}
}

func assertWebSafeEndpointProbeRegistration(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	var capabilityEnabled, methodsEnabled, corsOptionsEnabled, profileCapability, profileSkill, mappingEnabled bool
	if err := pool.QueryRow(ctx, `
		SELECT enabled,
		       input_schema->'properties'->'method'->'enum' @> '["GET","HEAD","OPTIONS"]'::jsonb,
		       input_schema->'properties' ? 'origin' AND input_schema->'properties' ? 'access_control_request_method'
		FROM capabilities WHERE capability_key='web.safe_endpoint_probe'
	`).Scan(&capabilityEnabled, &methodsEnabled, &corsOptionsEnabled); err != nil {
		t.Fatalf("read Web endpoint capability contract: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT requested_capabilities ? 'web.safe_endpoint_probe',
		       allowed_skills ? 'web-safe-endpoint-probe'
		FROM agent_profiles WHERE name='WEB_SECURITY_SPECIALIST' AND project_id IS NULL
	`).Scan(&profileCapability, &profileSkill); err != nil {
		t.Fatalf("read Web specialist endpoint probe contract: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM capability_tools mapping
			JOIN capabilities capability ON capability.id=mapping.capability_id
			JOIN tool_versions version ON version.id=mapping.tool_version_id AND version.status='ACTIVE'
			JOIN tools tool ON tool.id=version.tool_id AND tool.enabled=TRUE
			WHERE capability.capability_key='web.safe_endpoint_probe'
			  AND tool.tool_key='builtin.web.safe_endpoint_probe'
		)
	`).Scan(&mappingEnabled); err != nil {
		t.Fatalf("read Web endpoint tool mapping: %v", err)
	}
	if !capabilityEnabled || !methodsEnabled || !corsOptionsEnabled || !profileCapability || !profileSkill || !mappingEnabled {
		t.Fatalf("Web endpoint probe registration incomplete: capability=%v methods=%v cors_options=%v profile_capability=%v profile_skill=%v mapping=%v",
			capabilityEnabled, methodsEnabled, corsOptionsEnabled, profileCapability, profileSkill, mappingEnabled)
	}
	var tcpCapabilityEnabled, portsParameterEnabled, outputContractEnabled, tcpMappingEnabled bool
	var tcpMaxDuration, tcpMaxOutput int64
	if err := pool.QueryRow(ctx, `
		SELECT capability.enabled,
		       capability.input_schema->'properties' ? 'ports',
		       capability.output_schema->'required' ? 'ports',
		       version.max_duration_seconds,
		       version.max_output_bytes,
		       EXISTS (
		         SELECT 1 FROM capability_tools mapping
		         WHERE mapping.capability_id=capability.id
		           AND mapping.tool_version_id=version.id
		       )
		FROM capabilities capability
		JOIN tools tool ON tool.tool_key='builtin.kali.nmap_tcp_fingerprint'
		JOIN tool_versions version ON version.tool_id=tool.id AND version.status='ACTIVE'
		WHERE capability.capability_key='web.tcp_service_fingerprint'
		ORDER BY version.created_at DESC
		LIMIT 1
	`).Scan(&tcpCapabilityEnabled, &portsParameterEnabled, &outputContractEnabled,
		&tcpMaxDuration, &tcpMaxOutput, &tcpMappingEnabled); err != nil {
		t.Fatalf("read AI-directed TCP assessment contract: %v", err)
	}
	if !tcpCapabilityEnabled || !portsParameterEnabled || !outputContractEnabled ||
		tcpMaxDuration != 0 || tcpMaxOutput != 0 || !tcpMappingEnabled {
		t.Fatalf("AI-directed TCP contract incomplete: enabled=%v ports=%v output=%v duration=%d output_bytes=%d mapping=%v",
			tcpCapabilityEnabled, portsParameterEnabled, outputContractEnabled, tcpMaxDuration, tcpMaxOutput, tcpMappingEnabled)
	}

	var llmCapabilityEnabled, llmMethodSchemaEnabled, llmOutputContractEnabled, llmMappingEnabled, llmProfileCapability, llmProfileSkill bool
	var llmMaxDuration, llmMaxOutput int64
	if err := pool.QueryRow(ctx, `
		SELECT capability.enabled,
		       capability.input_schema->'properties' ? 'method',
		       capability.output_schema->'required' ? 'response',
		       version.max_duration_seconds,
		       version.max_output_bytes,
		       EXISTS (
		         SELECT 1 FROM capability_tools mapping
		         WHERE mapping.capability_id=capability.id
		           AND mapping.tool_version_id=version.id
		       )
		FROM capabilities capability
		JOIN tools tool ON tool.tool_key='builtin.llm.safe_endpoint_probe'
		JOIN tool_versions version ON version.tool_id=tool.id AND version.status='ACTIVE'
		WHERE capability.capability_key='llm.safe_endpoint_probe'
		ORDER BY version.created_at DESC
		LIMIT 1
	`).Scan(&llmCapabilityEnabled, &llmMethodSchemaEnabled, &llmOutputContractEnabled,
		&llmMaxDuration, &llmMaxOutput, &llmMappingEnabled); err != nil {
		t.Fatalf("read active LLM endpoint probe contract: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		SELECT requested_capabilities ? 'llm.safe_endpoint_probe',
		       allowed_skills ? 'llm-safe-endpoint-probe'
		FROM agent_profiles WHERE name='LLM_SECURITY_SPECIALIST' AND project_id IS NULL
	`).Scan(&llmProfileCapability, &llmProfileSkill); err != nil {
		t.Fatalf("read LLM specialist endpoint probe binding: %v", err)
	}
	if !llmCapabilityEnabled || !llmMethodSchemaEnabled || !llmOutputContractEnabled ||
		llmMaxDuration != 0 || llmMaxOutput != 0 || !llmMappingEnabled || !llmProfileCapability || !llmProfileSkill {
		t.Fatalf("LLM endpoint probe registration incomplete: enabled=%v methods=%v output=%v duration=%d output_bytes=%d mapping=%v profile_capability=%v profile_skill=%v",
			llmCapabilityEnabled, llmMethodSchemaEnabled, llmOutputContractEnabled, llmMaxDuration, llmMaxOutput,
			llmMappingEnabled, llmProfileCapability, llmProfileSkill)
	}

}
