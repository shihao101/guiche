package memory

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
)

type memoryManagementRepositoryStub struct {
	Repository
	records          []Record
	candidates       []Candidate
	listedProject    string
	listedStatus     string
	candidateProject string
	accessUser       string
	accessProject    string
	accessIDs        []string
	listCalls        int
}

func (r *memoryManagementRepositoryStub) ListProjectRecords(_ context.Context, projectID, status string) ([]Record, error) {
	r.listCalls++
	r.listedProject, r.listedStatus = projectID, status
	return r.records, nil
}

func (r *memoryManagementRepositoryStub) ListPendingCandidates(_ context.Context, projectID string) ([]Candidate, error) {
	r.candidateProject = projectID
	return r.candidates, nil
}

func (r *memoryManagementRepositoryStub) RecordProjectAccess(_ context.Context, userID, projectID string, ids []string) error {
	r.accessUser, r.accessProject = userID, projectID
	r.accessIDs = append([]string(nil), ids...)
	return nil
}

type memoryProjectAuthorizerStub struct {
	err       error
	calls     int
	userID    string
	projectID string
}

func (a *memoryProjectAuthorizerStub) CheckProjectPermission(_ context.Context, userID, projectID string, _ ...string) error {
	a.calls++
	a.userID, a.projectID = userID, projectID
	return a.err
}

func TestListProjectRecordsAppliesProjectAuthorizationAndAccessAudit(t *testing.T) {
	repository := &memoryManagementRepositoryStub{
		records: []Record{
			{ID: "memory-1", ProjectID: "project-1", ScopeType: "PROJECT", Status: "ACTIVE"},
			{ID: "memory-2", ProjectID: "project-1", ScopeType: "RUN", Status: "ACTIVE"},
		},
	}
	authorizer := &memoryProjectAuthorizerStub{}
	service, err := NewService(repository, authorizer)
	if err != nil { t.Fatal(err) }
	items, err := service.ListProjectRecords(context.Background(), "user-1", "project-1", "ACTIVE")
	if err != nil { t.Fatalf("ListProjectRecords: %v", err) }
	if len(items) != 2 { t.Fatalf("record count = %d, want 2", len(items)) }
	if authorizer.calls != 1 || authorizer.userID != "user-1" || authorizer.projectID != "project-1" {
		t.Fatalf("Project authorization was not applied to requested identity/scope: %+v", authorizer)
	}
	if repository.listedProject != "project-1" || repository.listedStatus != "ACTIVE" {
		t.Fatalf("repository filter = %s/%s, want project-1/ACTIVE", repository.listedProject, repository.listedStatus)
	}
	if repository.accessUser != "user-1" || repository.accessProject != "project-1" ||
		!reflect.DeepEqual(repository.accessIDs, []string{"memory-1", "memory-2"}) {
		t.Fatalf("Memory READ audit = %+v, want both listed records", repository)
	}
}

func TestListProjectRecordsRejectsUnsupportedStatusBeforeQuery(t *testing.T) {
	repository := &memoryManagementRepositoryStub{}
	service, err := NewService(repository, &memoryProjectAuthorizerStub{})
	if err != nil { t.Fatal(err) }
	if _, err := service.ListProjectRecords(context.Background(), "user-1", "project-1", "TRUSTED"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unsupported status error = %v, want ErrInvalidInput", err)
	}
	if repository.listCalls != 0 {
		t.Fatal("invalid Memory status reached repository")
	}
}

func TestListProjectRecordsRejectsUnauthorizedProject(t *testing.T) {
	repository := &memoryManagementRepositoryStub{}
	authorizer := &memoryProjectAuthorizerStub{err: errors.New("forbidden")}
	service, err := NewService(repository, authorizer)
	if err != nil { t.Fatal(err) }
	if _, err := service.ListProjectRecords(context.Background(), "user-1", "project-2", ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("unauthorized Project list error = %v, want ErrForbidden", err)
	}
	if repository.listCalls != 0 {
		t.Fatal("unauthorized Memory list reached repository")
	}
}

func TestListPendingCandidatesIsProjectScopedAndAudited(t *testing.T) {
	repository := &memoryManagementRepositoryStub{
		candidates: []Candidate{
			{ID: "candidate-1", Memory: Record{ID: "memory-1", ProjectID: "project-1"}},
		},
	}
	service, err := NewService(repository, &memoryProjectAuthorizerStub{})
	if err != nil { t.Fatal(err) }
	items, err := service.ListPendingCandidates(context.Background(), "user-1", "project-1")
	if err != nil { t.Fatalf("ListPendingCandidates: %v", err) }
	if len(items) != 1 || repository.candidateProject != "project-1" {
		t.Fatalf("pending candidate result/scope = %+v / %q", items, repository.candidateProject)
	}
	if !reflect.DeepEqual(repository.accessIDs, []string{"memory-1"}) {
		t.Fatalf("candidate Memory access audit IDs = %v, want memory-1", repository.accessIDs)
	}
}

type memoryLifecycleRepositoryStub struct {
	*memoryManagementRepositoryStub
	versions []MemoryVersion
	updatedUser string
	updatedProject string
	updatedMemory string
	updatedStatus string
	updatedReason string
	expiration *time.Time
	expirationReason string
}

func (r *memoryLifecycleRepositoryStub) SetMemoryExpiration(_ context.Context, userID, projectID, memoryID string, validUntil *time.Time, reason string) error {
	r.updatedUser, r.updatedProject, r.updatedMemory = userID, projectID, memoryID
	r.expiration, r.expirationReason = validUntil, reason
	return nil
}

func (r *memoryLifecycleRepositoryStub) ListMemoryVersions(_ context.Context, projectID, memoryID string) ([]MemoryVersion, error) {
	r.updatedProject, r.updatedMemory = projectID, memoryID
	return r.versions, nil
}

func (r *memoryLifecycleRepositoryStub) UpdateMemoryStatus(_ context.Context, userID, projectID, memoryID, status, reason string) error {
	r.updatedUser, r.updatedProject, r.updatedMemory = userID, projectID, memoryID
	r.updatedStatus, r.updatedReason = status, reason
	return nil
}

func TestListMemoryVersionsRequiresProjectAuthorizationAndAuditsRead(t *testing.T) {
	base := &memoryManagementRepositoryStub{}
	repository := &memoryLifecycleRepositoryStub{
		memoryManagementRepositoryStub: base,
		versions: []MemoryVersion{{ID: "version-1", Version: 1}},
	}
	authorizer := &memoryProjectAuthorizerStub{}
	service, err := NewService(repository, authorizer)
	if err != nil { t.Fatal(err) }
	items, err := service.ListVersions(context.Background(), "user-1", "project-1", "memory-1")
	if err != nil { t.Fatalf("ListVersions: %v", err) }
	if len(items) != 1 || repository.updatedProject != "project-1" || repository.updatedMemory != "memory-1" {
		t.Fatalf("version query identity/scope mismatch: %+v", repository)
	}
	if base.accessUser != "user-1" || base.accessProject != "project-1" ||
		!reflect.DeepEqual(base.accessIDs, []string{"memory-1"}) {
		t.Fatalf("Memory version read audit = %+v", base)
	}
}

func TestUpdateStatusRequiresManageAuthorizationAndValidReason(t *testing.T) {
	base := &memoryManagementRepositoryStub{}
	repository := &memoryLifecycleRepositoryStub{memoryManagementRepositoryStub: base}
	authorizer := &memoryProjectAuthorizerStub{}
	service, err := NewService(repository, authorizer)
	if err != nil { t.Fatal(err) }
	if err := service.UpdateStatus(context.Background(), "user-1", "project-1", "memory-1", "ARCHIVED", " Reviewed and retained."); err != nil {
		t.Fatalf("UpdateStatus: %v", err)
	}
	if repository.updatedUser != "user-1" || repository.updatedStatus != "ARCHIVED" ||
		repository.updatedReason != "Reviewed and retained." {
		t.Fatalf("status transition input = %+v", repository)
	}
	if err := service.UpdateStatus(context.Background(), "user-1", "project-1", "memory-1", "ACTIVE", "again"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unsupported Memory status transition error = %v, want ErrInvalidInput", err)
	}
	if err := service.UpdateStatus(context.Background(), "user-1", "project-1", "memory-1", "INVALIDATED", " "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty Memory status reason error = %v, want ErrInvalidInput", err)
	}
}


func TestSetExpirationRequiresManagePermissionAndFutureDate(t *testing.T) {
	base := &memoryManagementRepositoryStub{}
	repository := &memoryLifecycleRepositoryStub{memoryManagementRepositoryStub: base}
	service, err := NewService(repository, &memoryProjectAuthorizerStub{})
	if err != nil { t.Fatal(err) }
	expiry := time.Now().Add(24*time.Hour).UTC()
	if err := service.SetExpiration(context.Background(), "user-1", "project-1", "memory-1", &expiry, "Retention review"); err != nil {
		t.Fatalf("SetExpiration: %v", err)
	}
	if repository.updatedUser != "user-1" || repository.updatedProject != "project-1" ||
		repository.updatedMemory != "memory-1" || repository.expiration == nil ||
		!repository.expiration.Equal(expiry) || repository.expirationReason != "Retention review" {
		t.Fatalf("expiration update mismatch: %+v", repository)
	}
	past := time.Now().Add(-time.Minute)
	if err := service.SetExpiration(context.Background(), "user-1", "project-1", "memory-1", &past, "Past date"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("past expiry error=%v, want ErrInvalidInput", err)
	}
	if err := service.SetExpiration(context.Background(), "user-1", "project-1", "memory-1", nil, "Clear expiry"); err != nil {
		t.Fatalf("clear expiry: %v", err)
	}
}

type memoryRelationshipServiceRepositoryStub struct {
	*memoryManagementRepositoryStub
	created RelationshipInput
	updatedRelationshipID string
	updatedStatus string
	updatedReason string
	items []Relationship
}

func (r *memoryRelationshipServiceRepositoryStub) ListRelationships(_ context.Context, projectID, memoryID string) ([]Relationship, error) {
	return r.items, nil
}

func (r *memoryRelationshipServiceRepositoryStub) CreateRelationship(_ context.Context, input RelationshipInput) (Relationship, error) {
	r.created = input
	return Relationship{
		ID:"relationship-1",ProjectID:input.ProjectID,
		SourceMemoryID:input.SourceMemoryID,TargetMemoryID:input.TargetMemoryID,
		RelationshipType:input.RelationshipType,Reason:input.Reason,Status:"ACTIVE",
	},nil
}

func (r *memoryRelationshipServiceRepositoryStub) SetRelationshipStatus(_ context.Context,userID,projectID,relationshipID,status,reason string) error {
	r.updatedRelationshipID=relationshipID
	r.updatedStatus=status
	r.updatedReason=reason
	return nil
}

func TestMemoryRelationshipServiceCreatesProjectScopedRelationship(t *testing.T) {
	repository:=&memoryRelationshipServiceRepositoryStub{memoryManagementRepositoryStub:&memoryManagementRepositoryStub{}}
	authorizer:=&memoryProjectAuthorizerStub{}
	service,err:=NewService(repository,authorizer)
	if err!=nil { t.Fatalf("NewService: %v",err) }
	item,err:=service.CreateRelationship(context.Background(),RelationshipInput{
		UserID:"user-1",ProjectID:"project-1",SourceMemoryID:"memory-1",
		TargetMemoryID:"memory-2",RelationshipType:"related_to",Reason:"Both memories describe the same authentication boundary.",
	})
	if err!=nil { t.Fatalf("CreateRelationship: %v",err) }
	if item.Status!="ACTIVE" || item.RelationshipType!="RELATED_TO" {
		t.Fatalf("created relationship = %+v",item)
	}
	if repository.created.UserID!="user-1" || repository.created.ProjectID!="project-1" ||
		repository.created.Reason!="Both memories describe the same authentication boundary." {
		t.Fatalf("relationship repository input = %+v",repository.created)
	}
}

func TestMemoryRelationshipServiceRejectsInvalidEdgesAndRequiresReasons(t *testing.T) {
	repository:=&memoryRelationshipServiceRepositoryStub{memoryManagementRepositoryStub:&memoryManagementRepositoryStub{}}
	service,err:=NewService(repository,&memoryProjectAuthorizerStub{})
	if err!=nil { t.Fatal(err) }
	cases:=[]RelationshipInput{
		{UserID:"user-1",ProjectID:"project-1",SourceMemoryID:"same",TargetMemoryID:"same",RelationshipType:"RELATED_TO",Reason:"Self edge"},
		{UserID:"user-1",ProjectID:"project-1",SourceMemoryID:"memory-1",TargetMemoryID:"memory-2",RelationshipType:"UNKNOWN",Reason:"Unknown type"},
		{UserID:"user-1",ProjectID:"project-1",SourceMemoryID:"memory-1",TargetMemoryID:"memory-2",RelationshipType:"RELATED_TO"},
	}
	for i,input:=range cases {
		if _,err:=service.CreateRelationship(context.Background(),input);!errors.Is(err,ErrInvalidInput) {
			t.Fatalf("invalid relationship case %d error=%v, want ErrInvalidInput",i,err)
		}
	}
	if err:=service.SetRelationshipStatus(context.Background(),"user-1","project-1","relationship-1","REMOVED"," ");!errors.Is(err,ErrInvalidInput) {
		t.Fatalf("empty relationship removal reason error=%v, want ErrInvalidInput",err)
	}
}

func TestMemoryRelationshipServiceRemovesRelationshipWithAuditableReason(t *testing.T) {
	repository:=&memoryRelationshipServiceRepositoryStub{memoryManagementRepositoryStub:&memoryManagementRepositoryStub{}}
	service,err:=NewService(repository,&memoryProjectAuthorizerStub{})
	if err!=nil { t.Fatal(err) }
	if err:=service.SetRelationshipStatus(context.Background(),"user-1","project-1","relationship-1","REMOVED","The target memory was found to be stale.");err!=nil {
		t.Fatalf("SetRelationshipStatus: %v",err)
	}
	if repository.updatedRelationshipID!="relationship-1" || repository.updatedStatus!="REMOVED" ||
		repository.updatedReason!="The target memory was found to be stale." {
		t.Fatalf("relationship state update = %+v",repository)
	}
}


func TestListMemoryRelationshipsAuditsEveryProjectMemoryRead(t *testing.T) {
	base:=&memoryManagementRepositoryStub{}
	repository:=&memoryRelationshipServiceRepositoryStub{
		memoryManagementRepositoryStub:base,
		items:[]Relationship{
			{ID:"relationship-1",SourceMemoryID:"memory-source",TargetMemoryID:"memory-target"},
			{ID:"relationship-2",SourceMemoryID:"memory-source",TargetMemoryID:"memory-third"},
		},
	}
	authorizer:=&memoryProjectAuthorizerStub{}
	service,err:=NewService(repository,authorizer)
	if err!=nil { t.Fatal(err) }
	items,err:=service.ListRelationships(context.Background(),"user-1","project-1","memory-source")
	if err!=nil { t.Fatalf("ListRelationships: %v",err) }
	if len(items)!=2 { t.Fatalf("relationship count=%d, want 2",len(items)) }
	want:=[]string{"memory-source","memory-target","memory-third"}
	if base.accessUser!="user-1"||base.accessProject!="project-1"||!reflect.DeepEqual(base.accessIDs,want) {
		t.Fatalf("relationship access audit user=%q project=%q ids=%v, want user-1/project-1/%v",base.accessUser,base.accessProject,base.accessIDs,want)
	}
	if authorizer.calls!=1 { t.Fatalf("project authorization calls=%d, want 1",authorizer.calls) }
}

