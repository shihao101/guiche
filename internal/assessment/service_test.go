package assessment

import (
	"context"
	"errors"
	"testing"
)

type fakeRepository struct {
	findings []Finding
	coverage []CoverageItem
	filter   Filter
	project  string
	engagement string
}

func (f *fakeRepository) ListFindings(_ context.Context, projectID, engagementID string, filter Filter) ([]Finding, error) {
	f.project, f.engagement, f.filter = projectID, engagementID, filter
	return f.findings, nil
}

func (f *fakeRepository) ListCoverage(_ context.Context, projectID, engagementID string, filter Filter) ([]CoverageItem, error) {
	f.project, f.engagement, f.filter = projectID, engagementID, filter
	return f.coverage, nil
}

func TestServiceRejectsInvalidFindingFilters(t *testing.T) {
	repository := &fakeRepository{}
	service, err := NewService(repository)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	tests := []struct {
		name string
		project string
		engagement string
		filter Filter
	}{
		{name: "missing project", engagement: "eng-1"},
		{name: "missing engagement", project: "project-1"},
		{name: "invalid status", project: "project-1", engagement: "eng-1", filter: Filter{Status: "OPEN"}},
		{name: "invalid domain", project: "project-1", engagement: "eng-1", filter: Filter{Domain: "NETWORK"}},
		{name: "excessive limit", project: "project-1", engagement: "eng-1", filter: Filter{Limit: 501}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if _, err := service.ListFindings(context.Background(), test.project, test.engagement, test.filter); !errors.Is(err, ErrInvalidQuery) {
				t.Fatalf("ListFindings error = %v, want ErrInvalidQuery", err)
			}
		})
	}
}

func TestServiceNormalizesFindingQuery(t *testing.T) {
	repository := &fakeRepository{findings: []Finding{{ID: "finding-1", Status: "CONFIRMED"}}}
	service, err := NewService(repository)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	items, err := service.ListFindings(context.Background(), "project-1", "eng-1", Filter{
		Status: " confirmed ", Domain: "api", Limit: 20,
	})
	if err != nil {
		t.Fatalf("ListFindings: %v", err)
	}
	if len(items) != 1 || repository.project != "project-1" || repository.engagement != "eng-1" ||
		repository.filter.Status != "CONFIRMED" || repository.filter.Domain != "API" ||
		repository.filter.Limit != 20 {
		t.Fatalf("query was not normalized or scoped: items=%+v repo=%+v", items, repository)
	}
}

func TestServiceSummarizesCoverageWithoutCountingBlockedAsAssessed(t *testing.T) {
	repository := &fakeRepository{coverage: []CoverageItem{
		{ID: "1", Status: "TESTED_NO_ISSUE"},
		{ID: "2", Status: "CANDIDATE_FOUND"},
		{ID: "3", Status: "CONFIRMED"},
		{ID: "4", Status: "BLOCKED"},
		{ID: "5", Status: "NOT_TESTED"},
		{ID: "6", Status: "NOT_APPLICABLE"},
		{ID: "7", Status: "NOT_ASSESSED"},
	}}
	service, err := NewService(repository)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	result, err := service.ListCoverage(context.Background(), "project-1", "eng-1", Filter{})
	if err != nil {
		t.Fatalf("ListCoverage: %v", err)
	}
	if result.Summary.Total != 7 || result.Summary.Assessed != 3 ||
		result.Summary.NoIssue != 1 || result.Summary.Candidates != 1 ||
		result.Summary.Confirmed != 1 || result.Summary.Blocked != 1 ||
		result.Summary.NotTested != 1 || result.Summary.NotApplicable != 1 ||
		result.Summary.NotAssessed != 1 {
		t.Fatalf("unexpected coverage counts: %+v", result.Summary)
	}
	if result.Summary.CompletionRate < 57.14 || result.Summary.CompletionRate > 57.15 {
		t.Fatalf("completion rate = %.4f, want about 57.14%%", result.Summary.CompletionRate)
	}
}

func TestServiceRejectsInvalidCoverageStatus(t *testing.T) {
	service, err := NewService(&fakeRepository{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if _, err := service.ListCoverage(context.Background(), "project-1", "eng-1", Filter{Status: "DISCOVERED"}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("ListCoverage error = %v, want ErrInvalidQuery", err)
	}
}
