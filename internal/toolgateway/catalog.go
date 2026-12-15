package toolgateway

import (
	"context"
	"fmt"
)

type CapabilityCatalogItem struct {
	CapabilityKey string `json:"capability_key"`
	Name string `json:"name"`
	Description string `json:"description"`
	Version string `json:"version"`
	EffectClass string `json:"effect_class"`
	RiskClass string `json:"risk_class"`
	Enabled bool `json:"enabled"`
	ToolKey string `json:"tool_key,omitempty"`
	ToolName string `json:"tool_name,omitempty"`
	ToolCategory string `json:"tool_category,omitempty"`
	ToolVersion string `json:"tool_version,omitempty"`
	HandlerAvailable bool `json:"handler_available"`
}

// ListCapabilityCatalog returns the persisted capability-to-tool contract and
// reports whether this API process has a matching executable handler registered.
func (s *Service) ListCapabilityCatalog(ctx context.Context) ([]CapabilityCatalogItem,error) {
	rows,err:=s.pool.Query(ctx,`
		SELECT capability.capability_key,capability.name,capability.description,capability.version,
		       capability.effect_class,capability.risk_class,capability.enabled,
		       COALESCE(tool.tool_key,''),COALESCE(tool.name,''),COALESCE(tool.category,''),COALESCE(implementation.version,'')
		FROM capabilities capability
		LEFT JOIN LATERAL (
			SELECT version.tool_id,version.version
			FROM capability_tools mapping
			JOIN tool_versions version ON version.id=mapping.tool_version_id AND version.status='ACTIVE'
			JOIN tools candidate ON candidate.id=version.tool_id AND candidate.enabled=TRUE
			WHERE mapping.capability_id=capability.id
			ORDER BY version.created_at DESC,candidate.tool_key
			LIMIT 1
		) implementation ON TRUE
		LEFT JOIN tools tool ON tool.id=implementation.tool_id
		ORDER BY capability.name,capability.capability_key
	`)
	if err!=nil{return nil,fmt.Errorf("list capability catalog: %w",err)}
	defer rows.Close()
	items:=make([]CapabilityCatalogItem,0)
	for rows.Next(){
		var item CapabilityCatalogItem
		if err:=rows.Scan(&item.CapabilityKey,&item.Name,&item.Description,&item.Version,
			&item.EffectClass,&item.RiskClass,&item.Enabled,&item.ToolKey,&item.ToolName,
			&item.ToolCategory,&item.ToolVersion);err!=nil{
			return nil,fmt.Errorf("scan capability catalog: %w",err)
		}
		if item.ToolKey!="" { _,item.HandlerAvailable=s.registry.Get(item.ToolKey) }
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,fmt.Errorf("iterate capability catalog: %w",err)}
	return items,nil
}
