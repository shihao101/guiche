package runtime

import (
	"context"
	"encoding/json"
	"fmt"
)

type AgentDelegationProfile struct {
	Name string `json:"name"`
	Domain string `json:"domain"`
	RequiredCapabilities []string `json:"required_capabilities"`
}

// ListAvailableDelegationProfiles returns only enabled Agent Definitions whose
// required capabilities are already inside the parent's immutable allowlist.
func (r *PostgresRepository) ListAvailableDelegationProfiles(ctx context.Context, projectID, runtimeRunID, domain string, allowedCapabilities []string) ([]AgentDelegationProfile, error) {
	if projectID == "" || runtimeRunID == "" || domain == "" || len(allowedCapabilities) == 0 {
		return nil, ErrAgentCollaborationInvalid
	}
	allowedJSON, err := json.Marshal(allowedCapabilities)
	if err != nil { return nil, err }
	rows, err := r.pool.Query(ctx, `
		SELECT name,domain,requested_capabilities
		FROM agent_profiles
		WHERE enabled=TRUE AND domain IN ($1,'GENERAL')
		  AND (project_id IS NULL OR (project_id=$2 AND created_by_run_id=$3))
		  AND jsonb_array_length(requested_capabilities)>0
		  AND $4::jsonb @> requested_capabilities
		ORDER BY CASE WHEN project_id IS NULL THEN 0 ELSE 1 END,name
		LIMIT 40
	`, domain, projectID, runtimeRunID, allowedJSON)
	if err != nil { return nil, fmt.Errorf("list available delegated Agent Definitions: %w", err) }
	defer rows.Close()
	items := make([]AgentDelegationProfile,0)
	for rows.Next() {
		var item AgentDelegationProfile
		var capabilities []byte
		if err := rows.Scan(&item.Name,&item.Domain,&capabilities); err != nil { return nil, err }
		if err := json.Unmarshal(capabilities,&item.RequiredCapabilities); err != nil { return nil, err }
		items = append(items,item)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return items,nil
}
