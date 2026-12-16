package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shihao101/guiche/internal/identity"
)

var planTempIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

func (r *PostgresRepository) GetPlanningContext(ctx context.Context, lease RunLease) (PlanningContext, error) {
	hash := sha256.Sum256([]byte(lease.Token))
	var valid bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM runtime_run_leases lease
			JOIN runtime_runs rr ON rr.id = lease.runtime_run_id AND rr.project_id = lease.project_id
			WHERE lease.runtime_run_id = $1 AND lease.project_id = $2
			  AND lease.worker_id = $3 AND lease.lease_token_hash = $4
			  AND lease.lease_generation = $5 AND lease.leased_until > NOW()
			  AND rr.lease_generation = lease.lease_generation
		)
	`, lease.Run.ID, lease.Run.ProjectID, lease.WorkerID, hash[:], lease.Generation).Scan(&valid)
	if err != nil {
		return PlanningContext{}, fmt.Errorf("verify run lease before building planning context: %w", err)
	}
	if !valid {
		return PlanningContext{}, ErrRunLeaseLost
	}

	item, err := scanRuntimeRun(r.pool.QueryRow(ctx, runtimeRunSelect+`
		WHERE rr.id = $1 AND rr.project_id = $2
	`, lease.Run.ID, lease.Run.ProjectID))
	if err != nil {
		return PlanningContext{}, fmt.Errorf("load run for planning context: %w", err)
	}
	var result PlanningContext
	result.Run = item
	if err := r.pool.QueryRow(ctx, `
		SELECT id::text FROM runtime_turns
		WHERE runtime_run_id = $1 AND turn_type IN ('USER_INSTRUCTION', 'REPLAN')
		ORDER BY turn_number DESC LIMIT 1
	`, item.ID).Scan(&result.TurnID); err != nil {
		return PlanningContext{}, fmt.Errorf("load initiating human or re-plan turn for Planner: %w", err)
	}
	var domains []byte
	err = r.pool.QueryRow(ctx, `
		SELECT e.name, e.description, e.domains, e.authorization_id::text
		FROM engagements e
		JOIN authorizations a ON a.id = e.authorization_id AND a.project_id = e.project_id
		WHERE e.id = $1 AND e.project_id = $2
		  AND e.status IN ('READY', 'RUNNING')
		  AND a.status = 'ACTIVE'
		  AND a.confirmed_by_user_id IS NOT NULL
		  AND a.confirmed_at IS NOT NULL
		  AND a.valid_from <= NOW()
		  AND (a.valid_until IS NULL OR a.valid_until > NOW())
	`, item.EngagementID, item.ProjectID).Scan(
		&result.EngagementName, &result.EngagementDescription, &domains, &result.AuthorizationID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PlanningContext{}, ErrAuthorizationLost
	}
	if err != nil {
		return PlanningContext{}, fmt.Errorf("load current engagement and authorization: %w", err)
	}
	if err := json.Unmarshal(domains, &result.Domains); err != nil {
		return PlanningContext{}, fmt.Errorf("decode engagement domains: %w", err)
	}

	rows, err := r.pool.Query(ctx, `
		SELECT target_type, target_value, normalized_value, constraints, scope_action
		FROM authorization_scopes
		WHERE project_id = $1 AND authorization_id = $2
		ORDER BY target_type, normalized_value, scope_action
	`, item.ProjectID, result.AuthorizationID)
	if err != nil {
		return PlanningContext{}, fmt.Errorf("load authorization scope: %w", err)
	}
	defer rows.Close()
	included := 0
	for rows.Next() {
		var target AuthorizationTarget
		var constraints []byte
		var action string
		if err := rows.Scan(&target.TargetType, &target.TargetValue, &target.NormalizedValue, &constraints, &action); err != nil {
			return PlanningContext{}, fmt.Errorf("scan authorization scope: %w", err)
		}
		if err := json.Unmarshal(constraints, &target.Constraints); err != nil {
			return PlanningContext{}, fmt.Errorf("decode authorization scope constraints: %w", err)
		}
		if action == "INCLUDE" {
			result.IncludedScopes = append(result.IncludedScopes, target)
			included++
		} else {
			result.ExcludedScopes = append(result.ExcludedScopes, target)
		}
	}
	if err := rows.Err(); err != nil {
		return PlanningContext{}, fmt.Errorf("iterate authorization scopes: %w", err)
	}
	if included == 0 {
		return PlanningContext{}, ErrAuthorizationLost
	}

	profileRows, err := r.pool.Query(ctx, `
		SELECT id::text, name, domain, description, version,
		       requested_capabilities, budget_defaults, is_dynamic
		FROM agent_profiles
		WHERE enabled = TRUE
		  AND (domain = ANY($1::text[]) OR domain = 'GENERAL')
		  AND (project_id IS NULL OR (project_id = $2 AND created_by_run_id = $3))
		ORDER BY is_dynamic, domain, name
	`, result.Domains, item.ProjectID, item.ID)
	if err != nil {
		return PlanningContext{}, fmt.Errorf("load registered Agent profiles for planning: %w", err)
	}
	for profileRows.Next() {
		var profile AgentProfileDefinition
		var requestedCapabilities, budgetDefaults []byte
		if err := profileRows.Scan(&profile.ID, &profile.Name, &profile.Domain, &profile.Description,
			&profile.Version, &requestedCapabilities, &budgetDefaults, &profile.IsDynamic); err != nil {
			profileRows.Close()
			return PlanningContext{}, fmt.Errorf("scan Agent profile definition: %w", err)
		}
		if err := json.Unmarshal(requestedCapabilities, &profile.RequestedCapabilities); err != nil {
			profileRows.Close()
			return PlanningContext{}, fmt.Errorf("decode Agent profile capabilities: %w", err)
		}
		if err := json.Unmarshal(budgetDefaults, &profile.BudgetDefaults); err != nil {
			profileRows.Close()
			return PlanningContext{}, fmt.Errorf("decode Agent profile budget defaults: %w", err)
		}
		profile.BudgetDefaults = mergeAgentBudgetDefaults(profile.BudgetDefaults, r.defaultAgentBudget)
		result.AvailableAgentProfiles = append(result.AvailableAgentProfiles, profile)
	}
	if err := profileRows.Err(); err != nil {
		profileRows.Close()
		return PlanningContext{}, fmt.Errorf("iterate registered Agent profiles: %w", err)
	}
	profileRows.Close()
	if len(result.AvailableAgentProfiles) == 0 {
		return PlanningContext{}, fmt.Errorf("%w: no enabled base Agent profiles are registered for the Engagement domains", ErrPlanInvalid)
	}

	capabilityRows, err := r.pool.Query(ctx, `
		SELECT capability.capability_key, capability.name, capability.description,
		       capability.version, capability.effect_class, capability.risk_class,
		       implementation.tool_key, implementation.tool_category, implementation.tool_version
		FROM capabilities capability
		JOIN LATERAL (
		    SELECT tool.tool_key, tool.category AS tool_category, version.version AS tool_version
		    FROM capability_tools mapping
		    JOIN tool_versions version ON version.id = mapping.tool_version_id AND version.status = 'ACTIVE'
		    JOIN tools tool ON tool.id = version.tool_id AND tool.enabled = TRUE
		    WHERE mapping.capability_id = capability.id
		    ORDER BY version.created_at DESC, tool.tool_key
		    LIMIT 1
		) implementation ON TRUE
		WHERE capability.enabled = TRUE
		  AND (
		      (capability.effect_class = 'READ_ONLY' AND capability.risk_class = 'R0')
		      OR
		      (capability.effect_class = 'CONTROLLED_ACTIVE' AND capability.risk_class = 'R1')
		      OR
		      (capability.effect_class = 'STATE_CHANGE' AND capability.risk_class = 'R2')
		  )
		ORDER BY capability.capability_key
	`)
	if err != nil {
		return PlanningContext{}, fmt.Errorf("load registered executable Capability definitions (R0/R1/R2): %w", err)
	}
	for capabilityRows.Next() {
		var capability PlanningCapabilityDefinition
		if err := capabilityRows.Scan(&capability.Key, &capability.Name, &capability.Description,
			&capability.Version, &capability.EffectClass, &capability.RiskClass,
			&capability.ToolKey, &capability.ToolCategory, &capability.ToolVersion); err != nil {
			capabilityRows.Close()
			return PlanningContext{}, fmt.Errorf("scan Capability definition: %w", err)
		}
		result.AvailableCapabilities = append(result.AvailableCapabilities, capability)
	}
	if err := capabilityRows.Err(); err != nil {
		capabilityRows.Close()
		return PlanningContext{}, fmt.Errorf("iterate registered Capabilities: %w", err)
	}
	capabilityRows.Close()
	if len(result.AvailableCapabilities) == 0 {
		return PlanningContext{}, fmt.Errorf("%w: no supported executable Capability implementation is registered", ErrPlanInvalid)
	}
	if err := r.populatePlanningHistory(ctx, &result); err != nil {
		return PlanningContext{}, fmt.Errorf("load prior execution state for adaptive planning: %w", err)
	}
	return result, nil
}

func (r *PostgresRepository) ValidatePlanProposal(ctx context.Context, planning PlanningContext, proposal PlanProposal) error {
	proposal.PlanTitle = strings.TrimSpace(proposal.PlanTitle)
	proposal.Objective = strings.TrimSpace(proposal.Objective)
	if proposal.PlanTitle == "" || len(proposal.PlanTitle) > 200 ||
		proposal.Objective == "" || len(proposal.Objective) > 4000 ||
		len(proposal.Tasks) == 0 {
		return fmt.Errorf("%w: title, objective or task count is invalid", ErrPlanInvalid)
	}
	domains := make(map[string]struct{}, len(planning.Domains))
	for _, domain := range planning.Domains {
		domains[domain] = struct{}{}
	}
	allowedTargets := make(map[string]struct{}, len(planning.IncludedScopes))
	for _, target := range effectiveAuthorizationTargets(planning.IncludedScopes, planning.ExcludedScopes) {
		allowedTargets[target] = struct{}{}
	}
	taskIDs := make(map[string]struct{}, len(proposal.Tasks))
	dependencies := make(map[string][]string, len(proposal.Tasks))
	for _, task := range proposal.Tasks {
		tempID := strings.TrimSpace(task.TemporaryID)
		if tempID != task.TemporaryID || !planTempIDPattern.MatchString(tempID) {
			return fmt.Errorf("%w: invalid temporary task ID", ErrPlanInvalid)
		}
		if _, exists := taskIDs[tempID]; exists {
			return fmt.Errorf("%w: duplicate temporary task ID", ErrPlanInvalid)
		}
		taskIDs[tempID] = struct{}{}
		domain := strings.ToUpper(strings.TrimSpace(task.Domain))
		if _, allowed := domains[domain]; !allowed || !supportedDomain(domain) {
			return fmt.Errorf("%w: task domain is not included in this Engagement", ErrPlanInvalid)
		}
		if len(strings.TrimSpace(task.Title)) == 0 || len(task.Title) > 160 ||
			len(task.Description) > 5000 || len(task.CompletionCriteria) == 0 {
			return fmt.Errorf("%w: task fields, capabilities or completion criteria are invalid", ErrPlanInvalid)
		}
		if len(task.TargetRefs) == 0 {
			return fmt.Errorf("%w: every task must include at least one authorized target", ErrPlanInvalid)
		}
		if err := validateAISelectedCapabilities(task.RequiredCapabilities); err != nil {
			return fmt.Errorf("%w: task capability selection is invalid: %v", ErrPlanInvalid, err)
		}
		seenTargets := make(map[string]struct{}, len(task.TargetRefs))
		for _, targetRef := range task.TargetRefs {
			canonical := strings.TrimSpace(targetRef)
			if canonical == "" || canonical != targetRef {
				return fmt.Errorf("%w: task target reference is invalid", ErrPlanInvalid)
			}
			if _, allowed := allowedTargets[canonical]; !allowed {
				return fmt.Errorf("%w: task target %s is outside included authorization scope", ErrPlanInvalid, canonical)
			}
			if _, duplicate := seenTargets[canonical]; duplicate {
				return fmt.Errorf("%w: task target reference is duplicated", ErrPlanInvalid)
			}
			seenTargets[canonical] = struct{}{}
		}
		// Capability selection is intentionally AI-led. Validate that every
		// selected capability is registered and executable below; do not impose
		// a per-domain passive-review baseline or fixed scan sequence.
		if _, ok := priorityValue(task.Priority); !ok {
			return fmt.Errorf("%w: unsupported task priority", ErrPlanInvalid)
		}
		if task.SuggestedAgentRole == "" {
			return fmt.Errorf("%w: task must reference a registered base Agent role", ErrPlanInvalid)
		}
		if task.DynamicAgent != nil {
			if err := validateAgentCreationProposal(planning, task); err != nil {
				return fmt.Errorf("%w: dynamic Agent proposal for task %s: %v", ErrPlanInvalid, task.TemporaryID, err)
			}
		}
		requiredCapabilitiesJSON, err := json.Marshal(task.RequiredCapabilities)
		if err != nil {
			return fmt.Errorf("%w: cannot encode required Agent capabilities", ErrPlanInvalid)
		}
		var profileEnabled bool
		err = r.pool.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM agent_profiles
				WHERE name = $1 AND enabled = TRUE AND domain IN ($2, 'GENERAL')
				  AND requested_capabilities @> $3::jsonb
				  AND (project_id IS NULL OR (project_id = $4 AND created_by_run_id = $5))
			)
		`, task.SuggestedAgentRole, domain, requiredCapabilitiesJSON, planning.Run.ProjectID, planning.Run.ID).Scan(&profileEnabled)
		if err != nil {
			return fmt.Errorf("validate base Agent profile: %w", err)
		}
		if !profileEnabled {
			return fmt.Errorf("%w: Agent role %s is not registered for domain %s", ErrPlanInvalid, task.SuggestedAgentRole, domain)
		}
		for _, key := range task.RequiredCapabilities {
			var registered bool
			err := r.pool.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM capabilities
					WHERE capability_key = $1 AND enabled = TRUE
					  AND (
					      (effect_class = 'READ_ONLY' AND risk_class = 'R0')
					      OR
					      (effect_class = 'CONTROLLED_ACTIVE' AND risk_class = 'R1')
					      OR
					      (effect_class = 'STATE_CHANGE' AND risk_class = 'R2')
					  )
				)
			`, key).Scan(&registered)
			if err != nil {
				return fmt.Errorf("validate capability %s: %w", key, err)
			}
			if !registered {
				return fmt.Errorf("%w: capability %s is not enabled for the supported V1.0 execution risk envelope", ErrPlanInvalid, key)
			}
		}
		dependencies[tempID] = append([]string(nil), task.Dependencies...)
	}
	for taskID, parents := range dependencies {
		seen := make(map[string]struct{}, len(parents))
		for _, parent := range parents {
			if _, ok := taskIDs[parent]; !ok || parent == taskID {
				return fmt.Errorf("%w: task dependency references an unknown or self task", ErrPlanInvalid)
			}
			if _, duplicate := seen[parent]; duplicate {
				return fmt.Errorf("%w: duplicate task dependency", ErrPlanInvalid)
			}
			seen[parent] = struct{}{}
		}
	}
	if hasDependencyCycle(dependencies) {
		return fmt.Errorf("%w: task dependency graph contains a cycle", ErrPlanInvalid)
	}
	return nil
}

func authorizationTargetReference(scope AuthorizationTarget) string {
	return strings.ToUpper(strings.TrimSpace(scope.TargetType)) + ":" + strings.TrimSpace(scope.NormalizedValue)
}

func validateAISelectedCapabilities(capabilities []string) error {
	if len(capabilities) == 0 {
		return errors.New("at least one registered capability must be selected")
	}
	seen := make(map[string]struct{}, len(capabilities))
	for _, capability := range capabilities {
		if capability == "" || strings.TrimSpace(capability) != capability {
			return errors.New("capability keys must be non-empty canonical values")
		}
		if _, duplicate := seen[capability]; duplicate {
			return fmt.Errorf("capability %q is duplicated", capability)
		}
		seen[capability] = struct{}{}
	}
	return nil
}

func supportedDomain(domain string) bool {
	switch domain {
	case "WEB", "API", "CLOUD", "MOBILE_APP", "MINI_PROGRAM", "LLM":
		return true
	default:
		return false
	}
}

func priorityValue(priority string) (int, bool) {
	switch strings.ToUpper(strings.TrimSpace(priority)) {
	case "CRITICAL":
		return 95, true
	case "HIGH":
		return 80, true
	case "MEDIUM":
		return 50, true
	case "LOW":
		return 20, true
	default:
		return 0, false
	}
}

func hasDependencyCycle(graph map[string][]string) bool {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(graph))
	var visit func(string) bool
	visit = func(node string) bool {
		switch state[node] {
		case visiting:
			return true
		case visited:
			return false
		}
		state[node] = visiting
		for _, parent := range graph[node] {
			if visit(parent) {
				return true
			}
		}
		state[node] = visited
		return false
	}
	for node := range graph {
		if state[node] == unvisited && visit(node) {
			return true
		}
	}
	return false
}

func (r *PostgresRepository) SavePlan(ctx context.Context, lease RunLease, proposal PlanProposal) (PlanRevision, []PlannedTask, error) {
	hash := sha256.Sum256([]byte(lease.Token))
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return PlanRevision{}, nil, fmt.Errorf("begin plan revision persistence: %w", err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if err := verifyRuntimeLease(ctx, tx, lease, hash[:]); err != nil {
		return PlanRevision{}, nil, err
	}

	var currentStatus string
	var nextRevision int
	var sourceCommandID, sourceControlTurnID string
	err = tx.QueryRow(ctx, `
		SELECT rr.status,
		       COALESCE(rr.source_command_id::text, ''),
		       COALESCE(rr.source_control_turn_id::text, '')
		FROM runtime_runs rr
		WHERE rr.id = $1 AND rr.project_id = $2
		FOR UPDATE OF rr
	`, lease.Run.ID, lease.Run.ProjectID).Scan(&currentStatus, &sourceCommandID, &sourceControlTurnID)
	if err != nil {
		return PlanRevision{}, nil, fmt.Errorf("lock runtime run before saving plan: %w", err)
	}
	if currentStatus != string(RunPlanning) {
		return PlanRevision{}, nil, fmt.Errorf("%w: plans can only be saved while PLANNING", ErrInvalidTransition)
	}
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(revision_number), 0) + 1
		FROM plan_revisions WHERE runtime_run_id = $1
	`, lease.Run.ID).Scan(&nextRevision); err != nil {
		return PlanRevision{}, nil, fmt.Errorf("allocate plan revision number: %w", err)
	}
	turnID := ""
	planJSON, err := json.Marshal(proposal)
	if err != nil {
		return PlanRevision{}, nil, fmt.Errorf("encode plan proposal: %w", err)
	}
	pendingTurnErr := tx.QueryRow(ctx, `
		SELECT id::text
		FROM runtime_turns
		WHERE runtime_run_id = $1 AND project_id = $2
		  AND turn_type = 'REPLAN'
		  AND status IN ('RECEIVED', 'PROCESSING')
		ORDER BY turn_number DESC
		LIMIT 1
		FOR UPDATE
	`, lease.Run.ID, lease.Run.ProjectID).Scan(&turnID)
	if pendingTurnErr == nil {
		command, updateErr := tx.Exec(ctx, `
			UPDATE runtime_turns
			SET status = 'COMPLETED',
			    output_summary = $3,
			    started_at = COALESCE(started_at, NOW()),
			    completed_at = NOW()
			WHERE id = $1 AND runtime_run_id = $2
			  AND turn_type = 'REPLAN' AND status IN ('RECEIVED', 'PROCESSING')
		`, turnID, lease.Run.ID, planJSON)
		if updateErr != nil {
			return PlanRevision{}, nil, fmt.Errorf("complete queued Coverage re-plan turn: %w", updateErr)
		}
		if command.RowsAffected() != 1 {
			return PlanRevision{}, nil, fmt.Errorf("%w: queued re-plan turn changed before plan persistence", ErrInvalidTransition)
		}
	} else if errors.Is(pendingTurnErr, pgx.ErrNoRows) {
		var turnNumber int
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(MAX(turn_number), 0) + 1
			FROM runtime_turns WHERE runtime_run_id = $1
		`, lease.Run.ID).Scan(&turnNumber); err != nil {
			return PlanRevision{}, nil, fmt.Errorf("allocate planning turn number: %w", err)
		}
		turnID, err = identity.NewUUID()
		if err != nil {
			return PlanRevision{}, nil, err
		}
		turnType := "INITIAL_PLAN"
		if nextRevision > 1 {
			turnType = "REPLAN"
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO runtime_turns (
				id, runtime_run_id, project_id, turn_number, turn_type,
				status, input_summary, output_summary, started_at, completed_at
			) VALUES ($1, $2, $3, $4, $5,
			          'COMPLETED', 'AI-generated structured plan', $6, NOW(), NOW())
		`, turnID, lease.Run.ID, lease.Run.ProjectID, turnNumber, turnType, planJSON)
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("persist planning turn: %w", err)
		}
	} else {
		return PlanRevision{}, nil, fmt.Errorf("load queued Coverage re-plan turn: %w", pendingTurnErr)
	}
	changeReason := "初始任务计划"
	if nextRevision > 1 {
		changeReason = "根据已执行任务结果与 Coverage 缺口自动重规划"
	}
	revisionID, err := identity.NewUUID()
	if err != nil {
		return PlanRevision{}, nil, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO plan_revisions (
			id, runtime_run_id, project_id, runtime_turn_id, revision_number,
			created_by_type, change_reason, plan, validation_status, validation_report
		) VALUES ($1, $2, $3, $4, $5, 'ORCHESTRATOR', $6, $7, 'VALID', '{}'::jsonb)
	`, revisionID, lease.Run.ID, lease.Run.ProjectID, turnID, nextRevision, changeReason, planJSON)
	if err != nil {
		return PlanRevision{}, nil, fmt.Errorf("persist plan revision: %w", err)
	}

	dynamicAgentNames := make(map[string]string)
	for _, task := range proposal.Tasks {
		if task.DynamicAgent == nil {
			continue
		}
		profileProposal := *task.DynamicAgent
		profileName, creationKey, err := dynamicAgentProfileIdentity(lease.Run.ID, task.TemporaryID, profileProposal)
		if err != nil {
			return PlanRevision{}, nil, err
		}
		profileID, err := identity.NewUUID()
		if err != nil {
			return PlanRevision{}, nil, err
		}

		var baseProfileID, baseVersion, baseDescription string
		var inputSchema, outputSchema, allowedSkills, baseBudgetJSON []byte
		baseCapabilitiesJSON, err := json.Marshal(dynamicProfileCapabilities(profileProposal))
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("encode dynamic Agent base Capability set: %w", err)
		}
		if err := tx.QueryRow(ctx, `
			SELECT id::text, version, description, input_schema, output_schema,
			       allowed_skills, budget_defaults
			FROM agent_profiles
			WHERE name = $1 AND project_id IS NULL AND is_dynamic = FALSE AND enabled = TRUE
			  AND domain IN ($2, 'GENERAL')
			  AND requested_capabilities @> $3::jsonb
			FOR SHARE
		`, task.SuggestedAgentRole, strings.ToUpper(task.Domain), baseCapabilitiesJSON).Scan(
			&baseProfileID, &baseVersion, &baseDescription, &inputSchema, &outputSchema,
			&allowedSkills, &baseBudgetJSON,
		); err != nil {
			return PlanRevision{}, nil, fmt.Errorf("revalidate dynamic Agent base Definition %s: %w", task.SuggestedAgentRole, err)
		}
		var baseBudget map[string]int64
		if err := json.Unmarshal(baseBudgetJSON, &baseBudget); err != nil {
			return PlanRevision{}, nil, fmt.Errorf("decode base Agent budget defaults: %w", err)
		}
		if baseBudget == nil {
			baseBudget = make(map[string]int64)
		}
		baseBudget = mergeAgentBudgetDefaults(baseBudget, r.defaultAgentBudget)
		baseBudget, err = applyDynamicAgentBudgetOverrides(baseBudget, r.defaultAgentBudget, profileProposal.BudgetDefaults)
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("%w: dynamic Agent budget: %v", ErrPlanInvalid, err)
		}
		budgetJSON, err := json.Marshal(baseBudget)
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("encode dynamic Agent budget: %w", err)
		}
		capabilityJSON, err := json.Marshal(dynamicProfileCapabilities(profileProposal))
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("encode dynamic Agent capabilities: %w", err)
		}
		instructionsJSON, err := json.Marshal(map[string]any{
			"proposed_role": profileProposal.ProposedRole,
			"objective": profileProposal.Objective,
			"input_requirements": profileProposal.InputRequirements,
		})
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("encode dynamic Agent input requirements: %w", err)
		}
		description := fmt.Sprintf("%s Dynamic specialization of %s. Role: %s. Objective: %s",
			baseDescription, task.SuggestedAgentRole, profileProposal.ProposedRole, profileProposal.Objective)
		version := baseVersion + "-dynamic-" + creationKey[:12]
		var persistedName string
		err = tx.QueryRow(ctx, `
			INSERT INTO agent_profiles (
				id, name, domain, description, version, input_schema, output_schema,
				allowed_skills, requested_capabilities, budget_defaults, enabled,
				project_id, created_by_run_id, base_profile_id, creation_key,
				is_dynamic, dynamic_instructions
			) VALUES (
				$1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8::jsonb, $9::jsonb,
				$10::jsonb, TRUE, $11, $12, $13, $14, TRUE, $15::text
			)
			ON CONFLICT (project_id, created_by_run_id, creation_key) WHERE is_dynamic = TRUE
			DO UPDATE SET enabled = TRUE, updated_at = NOW()
			RETURNING name
		`, profileID, profileName, strings.ToUpper(task.Domain), description, version,
			inputSchema, outputSchema, allowedSkills, capabilityJSON, budgetJSON,
			lease.Run.ProjectID, lease.Run.ID, baseProfileID, creationKey, string(instructionsJSON),
		).Scan(&persistedName)
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("persist dynamic Agent Profile for task %s: %w", task.TemporaryID, err)
		}
		dynamicAgentNames[task.TemporaryID] = persistedName
	}

	taskIDs := make(map[string]string, len(proposal.Tasks))
	planned := make([]PlannedTask, 0, len(proposal.Tasks))
	for _, task := range proposal.Tasks {
		taskID, err := identity.NewUUID()
		if err != nil {
			return PlanRevision{}, nil, err
		}
		taskIDs[task.TemporaryID] = taskID
		priority, _ := priorityValue(task.Priority)
		agentRole := task.SuggestedAgentRole
		if dynamicName, ok := dynamicAgentNames[task.TemporaryID]; ok {
			agentRole = dynamicName
		}
		capabilitiesJSON, _ := json.Marshal(task.RequiredCapabilities)
		criteriaJSON, _ := json.Marshal(task.CompletionCriteria)
		targetRefsJSON, _ := json.Marshal(task.TargetRefs)
		taskPlan, _ := json.Marshal(task)
		status := "READY"
		if len(task.Dependencies) > 0 {
			status = "CREATED"
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO tasks (
				id, project_id, engagement_id, runtime_run_id, plan_revision_id,
				task_type, title, description, domain, suggested_agent_role,
				target_refs, required_capabilities, completion_criteria, status, priority,
				plan, created_by
			) VALUES (
				$1, $2, $3, $4, $5, 'AI_PLANNED', $6, $7, $8, $9,
				$10, $11, $12, $13, $14, $15, 'AI_ORCHESTRATOR'
			)
		`, taskID, lease.Run.ProjectID, lease.Run.EngagementID, lease.Run.ID, revisionID,
			task.Title, task.Description, strings.ToUpper(task.Domain), agentRole,
			targetRefsJSON, capabilitiesJSON, criteriaJSON, status, priority, taskPlan)
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("persist planned task %s: %w", task.TemporaryID, err)
		}
		var profileBudgetJSON []byte
		if err := tx.QueryRow(ctx, `
			SELECT budget_defaults
			FROM agent_profiles
			WHERE name = $1 AND enabled = TRUE AND domain IN ($2, 'GENERAL')
			  AND (project_id IS NULL OR (project_id = $3 AND created_by_run_id = $4))
			FOR SHARE
		`, agentRole, strings.ToUpper(task.Domain), lease.Run.ProjectID, lease.Run.ID).Scan(&profileBudgetJSON); err != nil {
			return PlanRevision{}, nil, fmt.Errorf("load Agent execution budget for %s: %w", agentRole, err)
		}
		var profileBudgetDefaults map[string]int64
		if err := json.Unmarshal(profileBudgetJSON, &profileBudgetDefaults); err != nil {
			return PlanRevision{}, nil, fmt.Errorf("decode Agent execution budget for %s: %w", agentRole, err)
		}
		profileBudgetDefaults = mergeAgentBudgetDefaults(profileBudgetDefaults, r.defaultAgentBudget)
		limits := executionBudgetFromProfile(profileBudgetDefaults)
		_, err = tx.Exec(ctx, `
			INSERT INTO task_budgets (
				task_id, project_id, max_duration_seconds, max_iterations,
				max_tool_calls, max_model_calls, max_retries, max_concurrency,
				max_output_bytes, max_cpu_millis, max_memory_bytes, max_disk_bytes
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`, taskID, lease.Run.ProjectID, limits.MaxDurationSeconds, limits.MaxIterations,
			limits.MaxToolCalls, limits.MaxModelCalls, limits.MaxRetries,
			limits.MaxConcurrency, limits.MaxOutputBytes, limits.MaxCPUMillis, limits.MaxMemoryBytes, limits.MaxDiskBytes)
		if err != nil {
			return PlanRevision{}, nil, fmt.Errorf("persist default task budget for %s: %w", task.TemporaryID, err)
		}
		for _, criterion := range task.CompletionCriteria {
			coverageID, err := identity.NewUUID()
			if err != nil {
				return PlanRevision{}, nil, err
			}
			stableKey := coverageTestCaseKey(task.Domain, task.TargetRefs, criterion)
			_, err = tx.Exec(ctx, `
				INSERT INTO coverage_items (
					id, project_id, engagement_id, domain, category,
					test_dimension, test_case_key, description, priority,
					status, latest_task_id
				) VALUES ($1, $2, $3, $4, 'AI_TASK_CRITERION', $5, $6, $5, $7, 'PLANNED', $8)
				ON CONFLICT (engagement_id, asset_id, domain, category, test_case_key)
				DO UPDATE SET
					description = EXCLUDED.description,
					latest_task_id = EXCLUDED.latest_task_id,
					status = CASE
						WHEN coverage_items.status IN ('TESTED_NO_ISSUE', 'CANDIDATE_FOUND', 'CONFIRMED', 'NOT_APPLICABLE', 'EXCLUDED')
						 AND (SELECT runtime_run_id FROM tasks WHERE id = coverage_items.latest_task_id)
						     = (SELECT runtime_run_id FROM tasks WHERE id = EXCLUDED.latest_task_id)
							THEN coverage_items.status
						ELSE 'PLANNED'
					END,
					blocker_reason = CASE
						WHEN coverage_items.status IN ('BLOCKED', 'NOT_TESTED')
						 AND (SELECT runtime_run_id FROM tasks WHERE id = coverage_items.latest_task_id)
						     = (SELECT runtime_run_id FROM tasks WHERE id = EXCLUDED.latest_task_id)
							THEN coverage_items.blocker_reason
						ELSE NULL
					END,
					updated_at = NOW()
			`, coverageID, lease.Run.ProjectID, lease.Run.EngagementID,
					strings.ToUpper(task.Domain), criterion, stableKey, priority, taskID)
			if err != nil {
				return PlanRevision{}, nil, fmt.Errorf("persist coverage criterion for %s: %w", task.TemporaryID, err)
			}
		}
		planned = append(planned, PlannedTask{
			ID: taskID, RuntimeRunID: lease.Run.ID, PlanRevisionID: revisionID,
			ProjectID: lease.Run.ProjectID, EngagementID: lease.Run.EngagementID,
			Title: task.Title, Description: task.Description, Domain: strings.ToUpper(task.Domain),
			TaskType: "AI_PLANNED", Priority: priority, AgentRole: agentRole,
			RequiredCapabilities: task.RequiredCapabilities, CompletionCriteria: task.CompletionCriteria,
			Dependencies: task.Dependencies, TargetRefs: task.TargetRefs,
		})
	}
	for _, task := range proposal.Tasks {
		for _, dependency := range task.Dependencies {
			_, err := tx.Exec(ctx, `
				INSERT INTO task_dependencies (project_id, task_id, depends_on_task_id, dependency_type)
				VALUES ($1, $2, $3, 'REQUIRES_COMPLETION')
			`, lease.Run.ProjectID, taskIDs[task.TemporaryID], taskIDs[dependency])
			if err != nil {
				return PlanRevision{}, nil, fmt.Errorf("persist task dependency %s -> %s: %w", task.TemporaryID, dependency, err)
			}
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE runtime_runs
		SET current_plan_revision_id = $3, status = 'RUNNING', updated_at = NOW()
		WHERE id = $1 AND project_id = $2
	`, lease.Run.ID, lease.Run.ProjectID, revisionID)
	if err != nil {
		return PlanRevision{}, nil, fmt.Errorf("activate plan revision: %w", err)
	}
	if sourceCommandID != "" {
		if _, err := tx.Exec(ctx, "UPDATE commands SET status = 'COMPLETED', updated_at = NOW() WHERE id = $1", sourceCommandID); err != nil {
			return PlanRevision{}, nil, fmt.Errorf("complete source user command: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `
		UPDATE runtime_turns SET status = 'COMPLETED', completed_at = NOW()
		WHERE runtime_run_id = $1 AND turn_type = 'USER_INSTRUCTION' AND status = 'RECEIVED'
	`, lease.Run.ID); err != nil {
		return PlanRevision{}, nil, fmt.Errorf("complete user instruction turn: %w", err)
	}
	eventSummary := "AI 已生成并通过 Go 校验的初始任务计划。"
	if nextRevision > 1 {
		eventSummary = "AI 已根据运行结果和 Coverage 缺口生成新的计划修订。"
	}
	planEventPayload := map[string]any{
		"run_id": lease.Run.ID, "revision_id": revisionID,
		"revision_number": nextRevision, "task_count": len(planned),
		"runtime_turn_id": turnID,
	}
	if err := appendRuntimeEvent(ctx, tx, lease.Run.ProjectID, lease.Run.EngagementID, "",
		"PLAN_REVISION_CREATED", eventSummary, planEventPayload); err != nil {
		return PlanRevision{}, nil, err
	}
	if sourceControlTurnID != "" {
		planSummary, marshalErr := json.Marshal(map[string]any{
			"revision_id": revisionID,
			"revision_number": nextRevision,
			"plan_title": proposal.PlanTitle,
			"objective": proposal.Objective,
			"reasoning_summary": proposal.ReasoningSummary,
			"task_count": len(planned),
			"coverage_goals": proposal.CoverageGoals,
			"blocked_questions": proposal.BlockedQuestions,
			"completion_conditions": proposal.CompletionConditions,
		})
		if marshalErr != nil {
			return PlanRevision{}, nil, fmt.Errorf("encode Manual Console plan summary: %w", marshalErr)
		}
		command, updateErr := tx.Exec(ctx, `
			UPDATE control_turns
			SET plan_summary = $2::jsonb
			WHERE id = $1 AND project_id = $3
			  AND status NOT IN ('COMPLETED', 'FAILED', 'CANCELLED')
		`, sourceControlTurnID, planSummary, lease.Run.ProjectID)
		if updateErr != nil {
			return PlanRevision{}, nil, fmt.Errorf("persist Manual Console AI plan summary: %w", updateErr)
		}
		if command.RowsAffected() != 1 {
			return PlanRevision{}, nil, fmt.Errorf("%w: Manual Console Control Turn is no longer active", ErrAuthorizationLost)
		}
		if err := appendControlTurnEventInTx(ctx, tx, sourceControlTurnID,
			"PLAN_REVISION_CREATED", planEventPayload); err != nil {
			return PlanRevision{}, nil, err
		}
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM runtime_run_leases
		WHERE runtime_run_id = $1 AND worker_id = $2
		  AND lease_generation = $3 AND lease_token_hash = $4
	`, lease.Run.ID, lease.WorkerID, lease.Generation, hash[:]); err != nil {
		return PlanRevision{}, nil, fmt.Errorf("release planning lease: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return PlanRevision{}, nil, fmt.Errorf("commit plan revision and tasks: %w", err)
	}
	return PlanRevision{
		ID: revisionID, RuntimeRunID: lease.Run.ID, ProjectID: lease.Run.ProjectID,
		TurnID: turnID, RevisionNumber: nextRevision, ChangeReason: changeReason,
		Plan: proposal, CreatedAt: time.Now().UTC(),
	}, planned, nil
}
