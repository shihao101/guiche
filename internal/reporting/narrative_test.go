package reporting

import (
	"strings"
	"testing"
	"time"
)

func narrativeSnapshot() ReportSnapshot {
	evidence := EvidenceSnapshot{
		ID: "evidence-1", Title: "Synthetic API schema", SourceType: "USER_UPLOAD",
		ContentType: "application/json", ContentHash: strings.Repeat("a", 64),
		IntegrityState: "VALID", RedactionState: "NOT_REQUIRED",
		CollectedAt: time.Date(2026, 12, 15, 1, 0, 0, 0, time.UTC),
	}
	return ReportSnapshot{
		ID: "snapshot-1", ProjectID: "project-1", GeneratedAt: time.Now().UTC(),
		Report: Report{ID: "report-1", ProjectID: "project-1", Title: "Evidence grounded report", ReportType: ReportProject},
		Project: ProjectSnapshot{ID: "project-1", Name: "Synthetic Project"},
		Findings: []FindingSnapshot{{
			ID: "finding-1", Title: "API schema security requirement missing",
			Status: "UNDER_REVIEW", Severity: "LOW", Confidence: "HIGH",
			Evidence: []EvidenceSnapshot{evidence},
		}},
		Evidence: []EvidenceSnapshot{evidence, {
			ID: "evidence-2", Title: "Unlinked supplemental artifact", SourceType: "USER_UPLOAD",
			ContentType: "text/plain", ContentHash: strings.Repeat("b", 64),
			IntegrityState: "VALID", RedactionState: "NOT_REQUIRED",
			CollectedAt: time.Date(2026, 12, 15, 1, 1, 0, 0, time.UTC),
		}},
		Coverage: []CoverageSnapshot{{
			ID: "coverage-1", Domain: "API", TestDimension: "Runtime authentication",
			Status: "BLOCKED", BlockerReason: "No runtime credentials provided",
		}},
	}
}

func validNarrativeJSON() string {
	return `{
		"executive_summary": {
			"text": "快照中记录了一个需要进一步复核的 API 候选问题。",
			"finding_ids": ["finding-1"],
			"evidence_ids": ["evidence-1"],
			"coverage_ids": []
		},
		"risk_analysis": [{
			"text": "现有静态 Schema 证据不能证明运行时接口缺少认证。",
			"finding_ids": ["finding-1"],
			"evidence_ids": ["evidence-1"],
			"coverage_ids": []
		}],
		"priority_actions": [{
			"text": "在获得独立授权凭据后补充运行时认证验证。",
			"finding_ids": [],
			"evidence_ids": [],
			"coverage_ids": ["coverage-1"]
		}]
	}`
}

func TestValidateReportNarrativeRequiresSnapshotBoundReferences(t *testing.T) {
	t.Parallel()
	narrative, err := validateReportNarrative(validNarrativeJSON(), narrativeSnapshot())
	if err != nil {
		t.Fatalf("valid source-grounded narrative rejected: %v", err)
	}
	if narrative.ExecutiveSummary.Text == "" || len(narrative.RiskAnalysis) != 1 || len(narrative.PriorityActions) != 1 {
		t.Fatalf("validated narrative is incomplete: %+v", narrative)
	}
}

func TestValidateReportNarrativeRejectsUnknownIDsAndUnlinkedEvidence(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  string
	}{
		{
			name: "unknown finding",
			raw: strings.Replace(validNarrativeJSON(), "finding-1", "finding-unknown", 1),
		},
		{
			name: "evidence not linked to cited finding",
			raw: strings.Replace(validNarrativeJSON(), "evidence-1", "evidence-2", 1),
		},
		{
			name: "missing citations",
			raw: strings.Replace(strings.Replace(validNarrativeJSON(), `"finding_ids": ["finding-1"],`, `"finding_ids": [],`, 1), `"evidence_ids": ["evidence-1"],`, `"evidence_ids": [],`, 1),
		},
		{
			name: "invalid evidence integrity",
			raw: validNarrativeJSON(),
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			snapshot := narrativeSnapshot()
			if testCase.name == "invalid evidence integrity" {
				snapshot.Evidence[0].IntegrityState = "PENDING"
				snapshot.Findings[0].Evidence[0].IntegrityState = "PENDING"
			}
			if _, err := validateReportNarrative(testCase.raw, snapshot); err == nil {
				t.Fatal("narrative without valid snapshot-bound references was accepted")
			}
		})
	}
}

func TestRenderIncludesValidatedAINarrativeAndModelProvenance(t *testing.T) {
	t.Parallel()
	document := BuildDocument(narrativeSnapshot())
	document.Narrative = ReportNarrative{
		Status: "GENERATED",
		ExecutiveSummary: ReportNarrativeClaim{
			Text: "候选问题需要进一步复核。",
			FindingIDs: []string{"finding-1"},
			EvidenceIDs: []string{"evidence-1"},
		},
		RiskAnalysis: []ReportNarrativeClaim{{
			Text: "静态 Schema 证据不能确认运行时认证状态。",
			FindingIDs: []string{"finding-1"},
			EvidenceIDs: []string{"evidence-1"},
		}},
		PriorityActions: []ReportNarrativeClaim{{
			Text: "补充授权运行时验证。",
			CoverageIDs: []string{"coverage-1"},
		}},
		ModelID: "model-1", ModelName: "Test Model", InvocationID: "invocation-1",
	}
	markdown, err := Render(document, FormatMarkdown)
	if err != nil {
		t.Fatal(err)
	}
	html, err := Render(document, FormatHTML)
	if err != nil {
		t.Fatal(err)
	}
	for _, artifact := range [][]byte{markdown.Content, html.Content} {
		value := string(artifact)
		for _, required := range []string{"AI 辅助分析", "候选问题需要进一步复核", "finding-1", "evidence-1", "coverage-1", "invocation-1"} {
			if !strings.Contains(value, required) {
				t.Fatalf("rendered report omitted AI narrative provenance item %q", required)
			}
		}
	}
}

func TestBoundedNarrativeOutputTokensRespectConfiguredModelLimit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		configured int
		want int
	}{
		{configured: 0, want: 1400},
		{configured: 128, want: 128},
		{configured: 1024, want: 1024},
		{configured: 8192, want: 1600},
	}
	for _, testCase := range tests {
		if got := boundedNarrativeOutputTokens(testCase.configured); got != testCase.want {
			t.Fatalf("boundedNarrativeOutputTokens(%d)=%d, want %d", testCase.configured, got, testCase.want)
		}
	}
}
