package asset

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRepository struct {
	created Asset
	createErr error
	listed []Asset
	filter Filter
	relation Relation
	relations []Relation
}

func (f *fakeRepository) Create(_ context.Context, item Asset) (Asset, error) {
	f.created = item
	if f.createErr != nil { return Asset{}, f.createErr }
	item.CreatedAt = time.Now().UTC()
	item.UpdatedAt = item.CreatedAt
	return item, nil
}
func (f *fakeRepository) List(_ context.Context, _ string, filter Filter) ([]Asset, error) {
	f.filter = filter
	return f.listed, nil
}
func (f *fakeRepository) CreateRelation(_ context.Context, item Relation) (Relation, error) {
	f.relation = item
	return item, nil
}
func (f *fakeRepository) ListRelations(context.Context, string, string) ([]Relation, error) {
	return f.relations, nil
}

func TestCreateAssetNeverInfersAuthorizationFromDiscovery(t *testing.T) {
	repository := &fakeRepository{}
	service, err := NewService(repository)
	if err != nil { t.Fatalf("NewService: %v", err) }
	created, err := service.Create(context.Background(), CreateInput{
		ProjectID: "project-1",
		AssetType: "domain",
		Domain: "web",
		Name: "Synthetic Web Target",
		Identifier: "WWW.Example.Test.",
		Criticality: "high",
		RiskPriority: 88,
	})
	if err != nil { t.Fatalf("Create: %v", err) }
	if created.NormalizedIdentifier != "www.example.test" { t.Fatalf("normalized identifier = %q", created.NormalizedIdentifier) }
	if created.SourceType != "USER_INPUT" || created.AuthorizationStatus != "UNKNOWN" {
		t.Fatalf("asset must remain untrusted and unauthorized until separately approved: %+v", created)
	}
	if repository.created.SourceType != "USER_INPUT" || repository.created.AuthorizationStatus != "UNKNOWN" {
		t.Fatalf("repository input contained unsafe authorization values: %+v", repository.created)
	}
	if created.Criticality != "HIGH" || created.RiskPriority != 88 {
		t.Fatalf("criticality or risk priority was not normalized: %+v", created)
	}
}

func TestCreateAssetRejectsMalformedIdentifiersAndMetadata(t *testing.T) {
	service, err := NewService(&fakeRepository{})
	if err != nil { t.Fatal(err) }
	tests := []struct { name string; input CreateInput }{
		{name:"invalid IP", input:CreateInput{ProjectID:"p",AssetType:"IP",Domain:"WEB",Name:"ip",Identifier:"999.1.1.1"}},
		{name:"domain URL components", input:CreateInput{ProjectID:"p",AssetType:"DOMAIN",Domain:"WEB",Name:"domain",Identifier:"example.test/path"}},
		{name:"credential-bearing URL", input:CreateInput{ProjectID:"p",AssetType:"URL",Domain:"WEB",Name:"url",Identifier:"https://user:pass@example.test/"}},
		{name:"control characters", input:CreateInput{ProjectID:"p",AssetType:"CLOUD_RESOURCE",Domain:"CLOUD",Name:"resource",Identifier:"cloud\nresource"}},
		{name:"oversized metadata", input:CreateInput{ProjectID:"p",AssetType:"LLM_APP",Domain:"LLM",Name:"llm",Identifier:"model://demo",Metadata:map[string]any{"data":string(make([]byte,9000))}}},
		{name:"unknown domain", input:CreateInput{ProjectID:"p",AssetType:"DOMAIN",Domain:"UNKNOWN",Name:"domain",Identifier:"example.test"}},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T){
			if _, err := service.Create(context.Background(),test.input); !errors.Is(err,ErrInvalidInput) {
				t.Fatalf("Create error = %v, want ErrInvalidInput",err)
			}
		})
	}
}

func TestListAssetNormalizesAndBoundsFilters(t *testing.T) {
	repository := &fakeRepository{}
	service, err := NewService(repository)
	if err != nil { t.Fatal(err) }
	_, err = service.List(context.Background(),"project-1",Filter{
		AssetType:"domain", Domain:"web", AuthorizationStatus:"unknown",
		Limit:25,
	})
	if err != nil { t.Fatalf("List: %v",err) }
	if repository.filter.AssetType!="DOMAIN" || repository.filter.Domain!="WEB" ||
		repository.filter.AuthorizationStatus!="UNKNOWN" || repository.filter.Limit!=25 {
		t.Fatalf("filter not normalized: %+v",repository.filter)
	}
	if _,err:=service.List(context.Background(),"project-1",Filter{Limit:501}); !errors.Is(err,ErrInvalidInput) {
		t.Fatalf("oversized list limit error = %v",err)
	}
}

func TestAssetRelationRequiresGroundedSourceAndConfidence(t *testing.T) {
	repository := &fakeRepository{}
	service,err:=NewService(repository)
	if err!=nil {t.Fatal(err)}
	_,err=service.CreateRelation(context.Background(),CreateRelationInput{
		ProjectID:"p",SourceID:"a",TargetID:"b",Relation:"depends_on",
		Confidence:"high",SourceRef:"Evidence: synthetic-1",
	})
	if err!=nil {t.Fatalf("CreateRelation: %v",err)}
	if repository.relation.Confidence!="HIGH" || repository.relation.Relation!="DEPENDS_ON" {
		t.Fatalf("relation values were not normalized: %+v",repository.relation)
	}
	if _,err=service.CreateRelation(context.Background(),CreateRelationInput{
		ProjectID:"p",SourceID:"a",TargetID:"b",Relation:"DEPENDS_ON",
		Confidence:"HIGH",
	}); !errors.Is(err,ErrInvalidInput) {
		t.Fatalf("relation without source_ref error = %v, want ErrInvalidInput",err)
	}
}
