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
		WITH RECURSIVE current_lineage(id,depth,path) AS (
			SELECT id,0,ARRAY[id] FROM agent_runs
			WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
			UNION ALL
			SELECT previous.id,current_lineage.depth+1,current_lineage.path || previous.id
			FROM agent_runs current
			JOIN current_lineage ON current.id=current_lineage.id
			JOIN agent_runs previous ON previous.id=current.resumes_agent_run_id
			WHERE previous.project_id=$2 AND previous.runtime_run_id=$3 AND NOT previous.id=ANY(current_lineage.path)
		),
		related_roots(id) AS (
			SELECT current.parent_agent_run_id
			FROM agent_runs current
			JOIN current_lineage ON current.id=current_lineage.id
			WHERE current.parent_agent_run_id IS NOT NULL
			UNION
			SELECT child.id
			FROM agent_runs child
			WHERE child.parent_agent_run_id IN (SELECT id FROM current_lineage)
			UNION
			SELECT sibling.id
			FROM agent_runs current
			JOIN current_lineage ON current.id=current_lineage.id
			JOIN agent_runs sibling ON sibling.parent_agent_run_id=current.parent_agent_run_id
			WHERE current.parent_agent_run_id IS NOT NULL
		),
		related_lineage(id,depth,path) AS (
			SELECT id,0,ARRAY[id] FROM related_roots WHERE id IS NOT NULL
			UNION ALL
			SELECT resumed.id,related_lineage.depth+1,related_lineage.path || resumed.id
			FROM agent_runs resumed
			JOIN related_lineage ON resumed.resumes_agent_run_id=related_lineage.id
			WHERE resumed.project_id=$2 AND resumed.runtime_run_id=$3 AND NOT resumed.id=ANY(related_lineage.path)
		)
		SELECT DISTINCT related.id::text,profile.name,task.title,related.status
		FROM related_lineage
		JOIN agent_runs related ON related.id=related_lineage.id
		JOIN agent_profiles profile ON profile.id=related.agent_profile_id
		JOIN tasks task ON task.id=related.task_id AND task.project_id=related.project_id
		WHERE related.id NOT IN (SELECT id FROM current_lineage)
		ORDER BY related.id::text
		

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

func (r *PostgresRepository) ListAgentRunResumeLineage(ctx context.Context, projectID, runtimeRunID, agentRunID string) ([]string, error) {
	if projectID == "" || runtimeRunID == "" || agentRunID == "" { return nil, ErrAgentCollaborationInvalid }
	rows, err := r.pool.Query(ctx, `
		WITH RECURSIVE lineage(id,resumes_agent_run_id,depth,path) AS (
			SELECT id,resumes_agent_run_id,0 AS depth,ARRAY[id]
			FROM agent_runs
			WHERE id=$1 AND project_id=$2 AND runtime_run_id=$3
			UNION ALL
			SELECT previous.id,previous.resumes_agent_run_id,lineage.depth+1,lineage.path || previous.id
			FROM agent_runs previous
			JOIN lineage ON previous.id=lineage.resumes_agent_run_id
			WHERE previous.project_id=$2 AND previous.runtime_run_id=$3 AND NOT previous.id=ANY(lineage.path)
		)
		SELECT id::text FROM lineage ORDER BY depth
	`, agentRunID, projectID, runtimeRunID)
	if err != nil { return nil, fmt.Errorf("list Agent resume lineage: %w", err) }
	defer rows.Close()
	ids := make([]string,0,4)
	for rows.Next() { var id string; if err := rows.Scan(&id); err != nil { return nil,err }; ids=append(ids,id) }
	if err := rows.Err(); err != nil { return nil,err }
	return ids,nil
}
