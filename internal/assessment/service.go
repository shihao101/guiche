package assessment

import (
	"context"
	"errors"
	"strings"
)

var (
	ErrRepositoryRequired = errors.New("assessment results repository is required")
	ErrInvalidQuery       = errors.New("assessment results query is invalid")
)

type Filter struct {
	Status string
	Domain string
	Limit  int
}

type Repository interface {
	ListFindings(ctx context.Context, projectID, engagementID string, filter Filter) ([]Finding, error)
	ListCoverage(ctx context.Context, projectID, engagementID string, filter Filter) ([]CoverageItem, error)
}

type Service struct {
	repository Repository
}

func NewService(repository Repository) (*Service, error) {
	if repository == nil {
		return nil, ErrRepositoryRequired
	}
	return &Service{repository: repository}, nil
}

func (s *Service) ListFindings(ctx context.Context, projectID, engagementID string, filter Filter) ([]Finding, error) {
	if s == nil || s.repository == nil || strings.TrimSpace(projectID) == "" || strings.TrimSpace(engagementID) == "" {
		return nil, ErrInvalidQuery
	}
	normalized, err := normalizeFilter(filter, findingStatuses)
	if err != nil {
		return nil, err
	}
	return s.repository.ListFindings(ctx, projectID, engagementID, normalized)
}

func (s *Service) ListCoverage(ctx context.Context, projectID, engagementID string, filter Filter) (CoverageResult, error) {
	if s == nil || s.repository == nil || strings.TrimSpace(projectID) == "" || strings.TrimSpace(engagementID) == "" {
		return CoverageResult{}, ErrInvalidQuery
	}
	normalized, err := normalizeFilter(filter, nil)
	if err != nil {
		return CoverageResult{}, err
	}
	items, err := s.repository.ListCoverage(ctx, projectID, engagementID, normalized)
	if err != nil {
		return CoverageResult{}, err
	}
	return CoverageResult{Items: items, Summary: summarizeCoverage(items)}, nil
}

var findingStatuses = map[string]struct{}{
	"CANDIDATE": {}, "UNDER_REVIEW": {}, "CONFIRMED": {},
	"REJECTED": {}, "DUPLICATE": {}, "ACCEPTED_RISK": {},
}

var coverageStatuses = map[string]struct{}{
	"NOT_ASSESSED": {}, "PLANNED": {}, "IN_PROGRESS": {},
	"TESTED_NO_ISSUE": {}, "CANDIDATE_FOUND": {}, "CONFIRMED": {},
	"NOT_APPLICABLE": {}, "BLOCKED": {}, "NOT_TESTED": {}, "EXCLUDED": {},
}

var validDomains = map[string]struct{}{
	"WEB": {}, "API": {}, "CLOUD": {}, "MOBILE_APP": {}, "MINI_PROGRAM": {}, "LLM": {}, "GENERAL": {},
}

func normalizeFilter(filter Filter, statuses map[string]struct{}) (Filter, error) {
	filter.Status = strings.ToUpper(strings.TrimSpace(filter.Status))
	filter.Domain = strings.ToUpper(strings.TrimSpace(filter.Domain))
	if filter.Limit <= 0 {
		filter.Limit = 100
	}
	if filter.Limit > 500 {
		return Filter{}, ErrInvalidQuery
	}
	if filter.Status != "" {
		if len(statuses) == 0 {
			if _, ok := coverageStatuses[filter.Status]; !ok {
				return Filter{}, ErrInvalidQuery
			}
		} else if _, ok := statuses[filter.Status]; !ok {
			return Filter{}, ErrInvalidQuery
		}
	}
	if filter.Domain != "" {
		if _, ok := validDomains[filter.Domain]; !ok {
			return Filter{}, ErrInvalidQuery
		}
	}
	return filter, nil
}

func summarizeCoverage(items []CoverageItem) CoverageSummary {
	summary := CoverageSummary{Total: len(items), ByStatus: make(map[string]int)}
	for _, item := range items {
		summary.ByStatus[item.Status]++
		switch item.Status {
		case "TESTED_NO_ISSUE":
			summary.Assessed++
			summary.NoIssue++
		case "CANDIDATE_FOUND":
			summary.Assessed++
			summary.Candidates++
		case "CONFIRMED":
			summary.Assessed++
			summary.Confirmed++
		case "BLOCKED":
			summary.Blocked++
		case "NOT_TESTED":
			summary.NotTested++
		case "NOT_APPLICABLE", "EXCLUDED":
			summary.NotApplicable++
		case "NOT_ASSESSED", "PLANNED", "IN_PROGRESS":
			summary.NotAssessed++
		}
	}
	if summary.Total > 0 {
		summary.CompletionRate = float64(summary.Assessed+summary.NotApplicable) / float64(summary.Total) * 100
	}
	return summary
}
