package runtime

import (
	"context"
	"fmt"
)

// ListAgentDelegationsForParent returns the complete cycle-safe delegation tree for one
// parent Agent Execution, ordered by creation time for deterministic replay. The caller
// applies the current Runtime Run's depth policy after loading the persisted lineage.
func (r *PostgresRepository) ListAgentDelegationsForParent(ctx context.Context, projectID, runtimeRunID, parentAgentRunID string) ([]AgentDelegation, error) {
	if projectID == "" || runtimeRunID == "" || parentAgentRunID == "" {
		return nil, ErrAgentCollaborationInvalid
	}
	rows, err := r.pool.Query(ctx, `
		WITH RECURSIVE lineage AS (
			SELECT id,resumes_agent_run_id,ARRAY[id] AS path FROM agent_runs
			WHERE id=$3 AND project_id=$1 AND runtime_run_id=$2
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,lineage.path || previous.id
			FROM agent_runs previous JOIN lineage ON previous.id=lineage.resumes_agent_run_id
			WHERE previous.project_id=$1 AND previous.runtime_run_id=$2
			  AND NOT previous.id=ANY(lineage.path)
		),
		delegation_tree(id,depth,path) AS (
			SELECT id,0,ARRAY[id] FROM agent_delegations
			WHERE project_id=$1 AND runtime_run_id=$2
			  AND parent_agent_run_id IN (SELECT id FROM lineage)
			UNION ALL
			SELECT child.id,parent.depth+1,parent.path || child.id
			FROM agent_delegations child
			JOIN delegation_tree parent ON child.parent_delegation_id=parent.id
			WHERE child.project_id=$1 AND child.runtime_run_id=$2
			  AND NOT child.id=ANY(parent.path)
		)
	`+agentDelegationSelect+`
		WHERE project_id=$1 AND runtime_run_id=$2 AND id IN (SELECT id FROM delegation_tree)
		ORDER BY created_at,id
	`, projectID, runtimeRunID, parentAgentRunID)
	if err != nil {
		return nil, fmt.Errorf("list Agent delegations: %w", err)
	}
	defer rows.Close()
	items := make([]AgentDelegation, 0)
	for rows.Next() {
		item, err := scanAgentDelegation(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Agent delegations: %w", err)
	}
	return items, nil
}
