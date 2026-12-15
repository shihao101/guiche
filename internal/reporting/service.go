package reporting

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/shihao101/guiche/internal/project"
)

const maxDownloadBytes = 64 << 20

type Service struct {
	repository *PostgresRepository
	storage *project.StorageManager
}

func NewService(repository *PostgresRepository, storage *project.StorageManager) (*Service,error) {
	if repository==nil||storage==nil{return nil,errors.New("report repository and project storage manager are required")}
	return &Service{repository:repository,storage:storage},nil
}

func (s *Service) CreateReport(ctx context.Context,projectID,userID string,input CreateReportInput)(Report,error){
	input.ReportType=ReportType(strings.TrimSpace(string(input.ReportType)))
	input.Title=strings.TrimSpace(input.Title)
	input.Description=strings.TrimSpace(input.Description)
	input.Language=strings.TrimSpace(input.Language)
	if projectID==""||userID==""||input.Title==""||len(input.Title)>200||len(input.Description)>4000{return Report{},ErrInvalidInput}
	switch input.ReportType{
	case ReportProject,ReportEngagement,ReportTechnical,ReportVulnerability,ReportCoverage:
	default:return Report{},ErrInvalidInput
	}
	if input.Language==""{input.Language="zh-CN"}
	if input.Language!="zh-CN"{return Report{},ErrInvalidInput}
	if input.ReportType==ReportProject&&input.EngagementID!=nil{return Report{},ErrInvalidInput}
	if input.ReportType!=ReportProject&&(input.EngagementID==nil||strings.TrimSpace(*input.EngagementID)==""){return Report{},ErrInvalidInput}
	return s.repository.CreateReport(ctx,projectID,userID,input)
}

func (s *Service) ListReports(ctx context.Context,projectID string)([]Report,error){return s.repository.ListReports(ctx,projectID)}
func (s *Service) GetReport(ctx context.Context,projectID,reportID string)(Report,error){return s.repository.GetReport(ctx,projectID,reportID)}

func (s *Service) Generate(ctx context.Context,projectID,reportID,userID string,input GenerateInput)(GenerationJob,error){
	if projectID==""||reportID==""||userID==""||len(input.IdempotencyKey)<8||len(input.IdempotencyKey)>128{return GenerationJob{},ErrInvalidInput}
	if err:=validateReportFormats(input.Formats);err!=nil{return GenerationJob{},err}
	return s.repository.CreateGenerationJob(ctx,projectID,reportID,userID,input)
}

func validateReportFormats(formats []Format) error {
	if len(formats)==0||len(formats)>2{return ErrInvalidInput}
	seen:=make(map[Format]bool,len(formats))
	for _,format:=range formats {
		if seen[format] { return ErrInvalidInput }
		seen[format]=true
		switch format { case FormatMarkdown,FormatHTML: default: return ErrUnsupportedFormat }
	}
	return nil
}
}

func (s *Service) GetJob(ctx context.Context,projectID,jobID string)(GenerationJob,error){return s.repository.GetGenerationJob(ctx,projectID,jobID)}
func (s *Service) ListVersions(ctx context.Context,projectID,reportID string)([]ReportVersion,error){return s.repository.ListVersions(ctx,projectID,reportID)}
func (s *Service) ListArtifacts(ctx context.Context,projectID,versionID string)([]Artifact,error){return s.repository.ListArtifacts(ctx,projectID,versionID)}

func (s *Service) DownloadArtifact(ctx context.Context,projectID,artifactID string)(Artifact,[]byte,error){
	artifact,key,err:=s.repository.GetArtifact(ctx,projectID,artifactID)
	if err!=nil{return Artifact{},nil,err}
	if artifact.Status!="COMPLETED"{return Artifact{},nil,ErrArtifactNotReady}
	storageIdentity,err:=s.repository.projectStorageIdentity(ctx,projectID)
	if err!=nil{return Artifact{},nil,err}
	content,err:=s.storage.ReadFile(storageIdentity,key,maxDownloadBytes)
	if err!=nil{return Artifact{},nil,fmt.Errorf("read report artifact: %w",err)}
	hash:=sha256.Sum256(content)
	if !strings.EqualFold(hex.EncodeToString(hash[:]),artifact.ContentHash){return Artifact{},nil,ErrArtifactIntegrity}
	if int64(len(content))!=artifact.SizeBytes{return Artifact{},nil,ErrArtifactIntegrity}
	return artifact,content,nil
}
