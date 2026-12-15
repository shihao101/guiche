package runtime

import (
	"context"
	"fmt"
)

func (r *PostgresRepository) ListRelatedAgentRuns(ctx context.Context, projectID, runtimeRunID, agentRunID string) ([]AgentRelatedRun, error) {
	if projectID == "" || runtimeRunID == "" || agentRunID == "" {
		return nil, ErrAgentCollaborationInvalid
	}
	rows, err := r.pool.Query(ctx, `
		SELECT related.id::text,profile.name,task.title,related.status
		FROM agent_runs current
		JOIN agent_runs related
		  ON related.project_id=current.project_id
		 AND related.runtime_run_id=current.runtime_run_id
		 AND related.id<>current.id
		JOIN agent_profiles profile ON profile.id=related.agent_profile_id
		JOIN tasks task ON task.id=related.task_id AND task.project_id=related.project_id
		WHERE current.id=$1 AND current.project_id=$2 AND current.runtime_run_id=$3
		  AND (
			related.id=current.parent_agent_run_id
			OR related.id=current.resumes_agent_run_id
			OR related.parent_agent_run_id=current.id
			OR related.parent_agent_run_id=current.resumes_agent_run_id
			OR related.resumes_agent_run_id=current.parent_agent_run_id
			OR (current.parent_agent_run_id IS NOT NULL AND related.parent_agent_run_id=current.parent_agent_run_id)
		  )
		ORDER BY related.created_at,related.id
		LIMIT 20
	`, agentRunID, projectID, runtimeRunID)
	if err != nil { return nil, fmt.Errorf("list related Agent Executions: %w", err) }
	defer rows.Close()
	items := make([]AgentRelatedRun,0)
	for rows.Next() {
		var item AgentRelatedRun
		if err := rows.Scan(&item.AgentRunID,&item.Role,&item.TaskTitle,&item.Status); err != nil { return nil, err }
		items = append(items,item)
	}
	if err := rows.Err(); err != nil { return nil, err }
	return items,nil
}
