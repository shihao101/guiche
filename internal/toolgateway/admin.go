package toolgateway

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

var (
	adminUUIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{8}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{4}-[a-fA-F0-9]{12}package toolgateway

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

)
	ErrToolNotFound = errors.New("Tool not found")
	ErrToolVersionNotFound = errors.New("Tool version not found")
	ErrToolStateInvalid = errors.New("Tool version state transition is invalid")
)

type ToolInventoryItem struct {
	ID string `json:"id"`
	ToolKey string `json:"tool_key"`
	Name string `json:"name"`
	Description string `json:"description"`
	Category string `json:"category"`
	Enabled bool `json:"enabled"`
	VersionID string `json:"version_id,omitempty"`
	Version string `json:"version,omitempty"`
	ImageReference string `json:"image_reference,omitempty"`
	ImageDigest string `json:"image_digest,omitempty"`
	VersionStatus string `json:"version_status,omitempty"`
	EffectClass string `json:"effect_class,omitempty"`
	RiskClass string `json:"risk_class,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (s *Service) ListToolInventory(ctx context.Context) ([]ToolInventoryItem,error) {
	rows,err:=s.pool.Query(ctx,`
		SELECT t.id::text,t.tool_key,t.name,t.description,t.category,t.enabled,
		       COALESCE(v.id::text,''),COALESCE(v.version,''),COALESCE(v.image_reference,''),
		       COALESCE(v.image_digest,''),COALESCE(v.status,''),COALESCE(v.effect_class,''),
		       COALESCE(v.risk_class,''),t.updated_at
		FROM tools t
		LEFT JOIN LATERAL(SELECT * FROM tool_versions WHERE tool_id=t.id ORDER BY CASE WHEN status='ACTIVE' THEN 0 ELSE 1 END,created_at DESC,version DESC LIMIT 1)v ON TRUE
		ORDER BY t.category,t.name
	`)
	if err!=nil{return nil,fmt.Errorf("list Tool inventory: %w",err)}
	defer rows.Close()
	items:=make([]ToolInventoryItem,0)
	for rows.Next(){var item ToolInventoryItem
		if err:=rows.Scan(&item.ID,&item.ToolKey,&item.Name,&item.Description,&item.Category,&item.Enabled,&item.VersionID,&item.Version,&item.ImageReference,&item.ImageDigest,&item.VersionStatus,&item.EffectClass,&item.RiskClass,&item.UpdatedAt);err!=nil{return nil,fmt.Errorf("scan Tool inventory: %w",err)}
		items=append(items,item)
	}
	if err:=rows.Err();err!=nil{return nil,fmt.Errorf("iterate Tool inventory: %w",err)}
	return items,nil
}

func (s *Service) SetToolEnabled(ctx context.Context,id string,enabled bool) error {
	if !adminUUIDPattern.MatchString(id) { return ErrToolNotFound }
	tag,err:=s.pool.Exec(ctx,`UPDATE tools SET enabled=$2,updated_at=NOW() WHERE id=$1`,id,enabled)
	if err!=nil{return fmt.Errorf("change Tool enabled state: %w",err)}
	if tag.RowsAffected()==0{return ErrToolNotFound}
	return nil
}

func (s *Service) SetToolVersionStatus(ctx context.Context,versionID,status string) error {
	if !adminUUIDPattern.MatchString(versionID) { return ErrToolVersionNotFound }
	status=strings.ToUpper(strings.TrimSpace(status))
	if status!="ACTIVE" && status!="DISABLED" && status!="RETIRED" {return ErrToolStateInvalid}
	tx,err:=s.pool.BeginTx(ctx,pgx.TxOptions{});if err!=nil{return err}
	defer func(){_ = tx.Rollback(ctx)}()
	var toolID string
	err=tx.QueryRow(ctx,`SELECT version.tool_id::text FROM tool_versions version JOIN tools tool ON tool.id=version.tool_id WHERE version.id=$1 FOR UPDATE OF tool`,versionID).Scan(&toolID)
	if errors.Is(err,pgx.ErrNoRows){return ErrToolVersionNotFound}
	if err!=nil{return fmt.Errorf("lock Tool version: %w",err)}
	if status=="ACTIVE" {
		if _,err:=tx.Exec(ctx,`UPDATE tool_versions SET status='RETIRED' WHERE tool_id=$1 AND status='ACTIVE' AND id<>$2`,toolID,versionID);err!=nil{return fmt.Errorf("retire previous Tool version: %w",err)}
	}
	if _,err:=tx.Exec(ctx,`UPDATE tool_versions SET status=$2 WHERE id=$1`,versionID,status);err!=nil{return fmt.Errorf("change Tool version state: %w",err)}
	if err:=tx.Commit(ctx);err!=nil{return fmt.Errorf("commit Tool version state: %w",err)}
	return nil
}


// ToolVersionItem is the immutable deployment metadata for one registered Tool
// version. The administration API exposes metadata only; it never pulls or runs
// an image as a side effect of browsing the inventory.
type ToolVersionItem struct {
	ID string `json:"id"`
	Version string `json:"version"`
	Status string `json:"status"`
	ImageReference string `json:"image_reference"`
	ImageDigest string `json:"image_digest"`
	EffectClass string `json:"effect_class"`
	RiskClass string `json:"risk_class"`
	MaxDurationSeconds int `json:"max_duration_seconds"`
	MaxOutputBytes int64 `json:"max_output_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// ListToolVersions returns the full immutable version history for a Tool.
func (s *Service) ListToolVersions(ctx context.Context, toolID string) ([]ToolVersionItem, error) {
	if !adminUUIDPattern.MatchString(toolID) { return nil, ErrToolNotFound }
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tools WHERE id=$1)`, toolID).Scan(&exists); err != nil {
		return nil, fmt.Errorf("check Tool existence: %w", err)
	}
	if !exists {
		return nil, ErrToolNotFound
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, version, status, COALESCE(image_reference,''), COALESCE(image_digest,''),
		       COALESCE(effect_class,''), COALESCE(risk_class,''), max_duration_seconds,
		       max_output_bytes, created_at
		FROM tool_versions
		WHERE tool_id=$1
		ORDER BY created_at DESC, version DESC, id
	`, toolID)
	if err != nil {
		return nil, fmt.Errorf("list Tool version history: %w", err)
	}
	defer rows.Close()
	items := make([]ToolVersionItem, 0)
	for rows.Next() {
		var item ToolVersionItem
		if err := rows.Scan(&item.ID, &item.Version, &item.Status, &item.ImageReference, &item.ImageDigest,
			&item.EffectClass, &item.RiskClass, &item.MaxDurationSeconds, &item.MaxOutputBytes, &item.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan Tool version history: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate Tool version history: %w", err)
	}
	return items, nil
}
