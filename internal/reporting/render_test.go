package reporting

import (
	"strings"
	"testing"
	"time"
)

func TestRenderMarkdownAndHTMLFromSameDocument(t *testing.T) {
	t.Parallel()
	snapshot := ReportSnapshot{
		ID:"snapshot-1", ProjectID:"project-1", GeneratedAt:time.Date(2026,12,15,1,2,3,0,time.UTC),
		Report:Report{ID:"report-1",ProjectID:"project-1",ReportType:ReportEngagement,Title:"API <script>alert(1)</script> 报告"},
		Project:ProjectSnapshot{ID:"project-1",Name:"示例项目"},
		Evidence:[]EvidenceSnapshot{{ID:"e1",Title:"请求响应",SourceType:"HTTP_RESPONSE",ContentType:"application/json",ContentHash:"deadbeef",IntegrityState:"VALID",RedactionState:"REDACTED",CollectedAt:time.Date(2026,12,15,1,0,0,0,time.UTC)}},
		Coverage:[]CoverageSnapshot{
			{ID:"c1",Domain:"API",TestDimension:"认证边界",Status:"BLOCKED",BlockerReason:"等待授权"},
			{ID:"c2",Domain:"API",TestDimension:"对象越权",Status:"NOT_TESTED"},
		},
		Findings:[]FindingSnapshot{
			{ID:"f1",Title:"IDOR 候选",Status:"CANDIDATE",Severity:"HIGH",Confidence:"MEDIUM",Evidence:[]EvidenceSnapshot{{ID:"e1",Title:"请求响应",ContentHash:"deadbeef",IntegrityState:"VALID"}}},
		},
	}
	document:=BuildDocument(snapshot)
	md,err:=Render(document,FormatMarkdown);if err!=nil{t.Fatal(err)}
	htmlArtifact,err:=Render(document,FormatHTML);if err!=nil{t.Fatal(err)}
	if !strings.Contains(string(md.Content),"BLOCKED")||!strings.Contains(string(md.Content),"NOT_TESTED"){t.Fatal("Markdown omitted unresolved Coverage")}
	if !strings.Contains(string(md.Content),"Coverage ID") || !strings.Contains(string(md.Content),"c1") { t.Fatal("Markdown omitted stable Coverage identifiers") }
	if !strings.Contains(string(md.Content),"Finding ID: f1") || !strings.Contains(string(md.Content),"Evidence ID：e1") { t.Fatal("Markdown omitted Finding/Evidence cross-reference identifiers") }
	if !strings.Contains(string(md.Content),"## Evidence 索引") || !strings.Contains(string(md.Content),"deadbeef") { t.Fatal("Markdown omitted the evidence provenance index") }
	if !strings.Contains(string(htmlArtifact.Content),"Coverage ID") || !strings.Contains(string(htmlArtifact.Content),"Finding ID：f1") || !strings.Contains(string(htmlArtifact.Content),"Evidence ID") { t.Fatal("HTML omitted source traceability identifiers") }
	if !strings.Contains(string(md.Content),"这不表示目标不存在漏洞"){t.Fatal("Markdown must not claim no vulnerabilities from empty results")}
	if !strings.Contains(string(htmlArtifact.Content),"&lt;script&gt;"){t.Fatal("HTML title was not escaped")}
	if strings.Contains(string(htmlArtifact.Content),"<script>alert(1)</script>"){t.Fatal("HTML must not emit untrusted markup")}
	if md.SHA256==""||htmlArtifact.SHA256==""||md.SHA256==htmlArtifact.SHA256{t.Fatal("formats must have independent content hashes")}
}

func TestRenderRejectsUnimplementedFormats(t *testing.T) {
	t.Parallel()
	if _,err:=Render(ReportDocument{},Format("PDF"));err==nil{t.Fatal("PDF must not be represented by a placeholder artifact")}
	if _,err:=Render(ReportDocument{},Format("DOCX"));err==nil{t.Fatal("DOCX must not be represented by a placeholder artifact")}
}

func TestBuildDocumentPreservesCoverageAndFindingBoundaries(t *testing.T) {
	t.Parallel()
	document:=BuildDocument(ReportSnapshot{
		Coverage:[]CoverageSnapshot{
			{Status:"TESTED_NO_ISSUE"},{Status:"CONFIRMED"},{Status:"NOT_TESTED"},{Status:"BLOCKED"},
		},
		Findings:[]FindingSnapshot{
			{Status:"CONFIRMED"},{Status:"CANDIDATE"},{Status:"UNDER_REVIEW"},{Status:"REJECTED"},
		},
	})
	if document.CoverageSummary.Total!=4||document.CoverageSummary.ByStatus["BLOCKED"]!=1{t.Fatalf("Coverage summary incorrect: %+v",document.CoverageSummary)}
	if document.ConfirmedFindings!=1||document.CandidateFindings!=2{t.Fatalf("finding summary incorrect: %+v",document)}
	hasNotTested, hasBlocked := false, false
	for _, item := range document.Limitations {
		if strings.Contains(item, "NOT_TESTED") { hasNotTested = true }
		if strings.Contains(item, "BLOCKED") { hasBlocked = true }
	}
	if !hasNotTested || !hasBlocked { t.Fatalf("limitations omitted unresolved Coverage states: %+v", document.Limitations) }
}
