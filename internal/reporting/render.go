package reporting

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"sort"
	"strings"
	"unicode/utf8"
	"time"
)

func BuildDocument(snapshot ReportSnapshot) ReportDocument {
	coverage := CoverageSummary{Total: len(snapshot.Coverage), ByStatus: make(map[string]int)}
	for _, item := range snapshot.Coverage {
		coverage.ByStatus[item.Status]++
	}
	assessed := 0
	for _, status := range []string{"TESTED_NO_ISSUE", "CANDIDATE_FOUND", "CONFIRMED", "NOT_APPLICABLE", "EXCLUDED"} {
		assessed += coverage.ByStatus[status]
	}
	if coverage.Total > 0 {
		coverage.CompletionRate = float64(assessed) / float64(coverage.Total) * 100
	}
	confirmed, candidates := 0, 0
	for _, finding := range snapshot.Findings {
		switch finding.Status {
		case "CONFIRMED":
			confirmed++
		case "CANDIDATE", "UNDER_REVIEW":
			candidates++
		}
	}
	limitations := make([]string, 0)
	for _, status := range []string{"NOT_ASSESSED", "PLANNED", "IN_PROGRESS", "NOT_TESTED", "BLOCKED"} {
		if count := coverage.ByStatus[status]; count > 0 {
			limitations = append(limitations, fmt.Sprintf("%s：%d 项", status, count))
		}
	}
	if len(snapshot.Coverage) == 0 {
		limitations = append(limitations, "该快照没有 Coverage 记录，不能据此推断目标不存在其他安全问题。")
	}
	if len(snapshot.Findings) == 0 {
		limitations = append(limitations, "该快照没有 Finding 记录；这不表示目标不存在漏洞。")
	} else if confirmed == 0 {
		limitations = append(limitations, "当前快照没有已确认漏洞；这不表示目标不存在漏洞，候选结果仍需复核。")
	}
	return ReportDocument{
		Snapshot: snapshot, CoverageSummary: coverage,
		ConfirmedFindings: confirmed, CandidateFindings: candidates,
		Limitations: limitations,
		Narrative: ReportNarrative{
			Status: "NOT_CONFIGURED",
			StatusMessage: "未配置 AI 叙述模型；本报告仍包含不可变快照、Finding、Evidence 与 Coverage 来源索引。",
		},
	}
}

func Render(document ReportDocument, format Format) (RenderedArtifact, error) {
	var content []byte
	var mimeType, extension string
	switch format {
	case FormatMarkdown:
		content = []byte(renderMarkdown(document))
		mimeType, extension = "text/markdown; charset=utf-8", ".md"
	case FormatHTML:
		rendered, err := renderHTML(document)
		if err != nil { return RenderedArtifact{}, err }
		content = rendered
		mimeType, extension = "text/html; charset=utf-8", ".html"
	default:
		return RenderedArtifact{}, fmt.Errorf("unsupported report format %q", format)
	}
	hash := sha256.Sum256(content)
	return RenderedArtifact{
		Format: format,
		Filename: safeReportFilename(document.Snapshot.Report.Title) + extension,
		MIMEType: mimeType,
		Content: content,
		SHA256: hex.EncodeToString(hash[:]),
	}, nil
}

func writeNarrativeMarkdown(b *strings.Builder, narrative ReportNarrative) {
	b.WriteString("## AI 辅助分析\n\n")
	if narrative.Status != "GENERATED" {
		fmt.Fprintf(b, "> %s（状态：%s）\n\n", markdownNarrativeText(narrative.StatusMessage), markdownInline(narrative.Status))
		return
	}
	b.WriteString("### 执行摘要\n\n")
	fmt.Fprintf(b, "%s\n\n", markdownNarrativeText(narrative.ExecutiveSummary.Text))
	writeNarrativeReferences(b, narrative.ExecutiveSummary)
	if len(narrative.RiskAnalysis) > 0 {
		b.WriteString("### 风险分析\n\n")
		for index, claim := range narrative.RiskAnalysis {
			fmt.Fprintf(b, "%d. %s\n", index+1, markdownNarrativeText(claim.Text))
			writeNarrativeReferences(b, claim)
		}
		b.WriteString("\n")
	}
	if len(narrative.PriorityActions) > 0 {
		b.WriteString("### 优先行动建议\n\n")
		for index, claim := range narrative.PriorityActions {
			fmt.Fprintf(b, "%d. %s\n", index+1, markdownNarrativeText(claim.Text))
			writeNarrativeReferences(b, claim)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "> 叙述模型：%s（%s）；调用 ID：%s。所有叙述项均通过当前快照 ID 引用校验。\n\n",
		markdownInline(narrative.ModelName), markdownInline(narrative.ModelID), markdownInline(narrative.InvocationID))
}

func writeNarrativeReferences(b *strings.Builder, claim ReportNarrativeClaim) {
	b.WriteString("   - 来源：")
	for _, id := range claim.FindingIDs { fmt.Fprintf(b, "Finding `%s`；", markdownInline(id)) }
	for _, id := range claim.EvidenceIDs { fmt.Fprintf(b, "Evidence `%s`；", markdownInline(id)) }
	for _, id := range claim.CoverageIDs { fmt.Fprintf(b, "Coverage `%s`；", markdownInline(id)) }
	b.WriteString("\n")
}

func markdownNarrativeText(value string) string {
	value = markdownParagraph(value)
	replacer := strings.NewReplacer(
		"#", "\\#", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]",
		"(", "\\(", ")", "\\)", "!", "\\!", "~", "\\~", "`", "\\`",
	)
	return replacer.Replace(value)
}
func renderMarkdown(document ReportDocument) string {
	var b strings.Builder
	s := document.Snapshot
	fmt.Fprintf(&b, "# %s\n\n", markdownInline(s.Report.Title))
	fmt.Fprintf(&b, "> 项目：%s  \n> 报告类型：%s  \n> 生成时间：%s  \n> 版本快照：%s\n\n",
		markdownInline(s.Project.Name), markdownInline(string(s.Report.ReportType)),
		s.GeneratedAt.UTC().Format(time.RFC3339), markdownInline(s.ID))
	b.WriteString("## 执行摘要\n\n")
	fmt.Fprintf(&b, "- 已确认 Finding：%d\n- 候选/待复核 Finding：%d\n- Coverage：%d 项，完成率 %.1f%%\n\n",
		document.ConfirmedFindings, document.CandidateFindings, document.CoverageSummary.Total, document.CoverageSummary.CompletionRate)
	b.WriteString("本报告仅反映所列快照和证据支持的结果。未测试、受阻或未验证项目不会被描述为已通过。\n\n")
	writeNarrativeMarkdown(&b, document.Narrative)
	b.WriteString("## 测试范围\n\n")
	if s.Engagement != nil {
		fmt.Fprintf(&b, "- 测试活动：%s\n- 活动状态：%s\n- 目标领域：%s\n",
			markdownInline(s.Engagement.Name), markdownInline(s.Engagement.Status), markdownInline(strings.Join(s.Engagement.Domains, "、")))
	} else {
		b.WriteString("- 范围：项目级快照\n")
	}
	b.WriteString("\n### 授权范围\n\n")
	if len(s.AuthorizationScope) == 0 { b.WriteString("- 未记录授权 Scope。\n") }
	for _, scope := range s.AuthorizationScope {
		fmt.Fprintf(&b, "- %s %s（%s）\n", markdownInline(scope.Action), markdownInline(scope.TargetType), markdownInline(scope.TargetValue))
	}
	b.WriteString("\n## 资产\n\n")
	if len(s.Assets) == 0 { b.WriteString("快照中没有资产记录。\n\n") } else {
		b.WriteString("| 名称 | 领域 | 类型 | 授权状态 | 重要性 |\n|---|---|---|---|---|\n")
		for _, a := range s.Assets {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", markdownCell(a.Name), markdownCell(a.Domain), markdownCell(a.AssetType), markdownCell(a.AuthorizationStatus), markdownCell(a.Criticality))
		}
		b.WriteString("\n")
	}
	b.WriteString("## Coverage 矩阵\n\n")
	fmt.Fprintf(&b, "总计 %d 项；完成率 %.1f%%。\n\n", document.CoverageSummary.Total, document.CoverageSummary.CompletionRate)
	if len(s.Coverage) == 0 { b.WriteString("没有 Coverage 记录。\n\n") } else {
		b.WriteString("| Coverage ID | 领域 | 测试维度 | 状态 | 优先级 | 阻塞/适用说明 |\n|---|---|---|---|---|---|\n")
		for _, item := range s.Coverage {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %d | %s |\n",
				markdownCell(item.ID), markdownCell(item.Domain), markdownCell(item.TestDimension), markdownCell(item.Status), item.Priority,
				markdownCell(firstNonEmpty(item.BlockerReason, item.ApplicabilityReason, item.Description)))
		}
		b.WriteString("\n")
	}
	b.WriteString("## Evidence 索引\n\n")
	if len(s.Evidence) == 0 {
		b.WriteString("快照中没有 Evidence 记录。\n\n")
	} else {
		b.WriteString("| Evidence ID | 标题 | 来源 | 内容类型 | SHA-256 | 完整性 | 脱敏状态 | 采集时间 |\n|---|---|---|---|---|---|---|---|\n")
		for _, item := range s.Evidence {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s | %s |\n", markdownCell(item.ID), markdownCell(item.Title), markdownCell(item.SourceType), markdownCell(item.ContentType), markdownCell(item.ContentHash), markdownCell(item.IntegrityState), markdownCell(item.RedactionState), markdownCell(item.CollectedAt.UTC().Format(time.RFC3339)))
		}
		b.WriteString("\n")
	}

	b.WriteString("## 漏洞发现\n\n")
	if len(s.Findings) == 0 { b.WriteString("快照中没有 Finding 记录；这不表示目标不存在漏洞。\n\n") }
	for index, f := range s.Findings {
		fmt.Fprintf(&b, "### %d. %s (Finding ID: %s)\n\n", index+1, markdownInline(f.Title), markdownInline(f.ID))
		fmt.Fprintf(&b, "- 状态：%s\n- 严重性：%s\n- 置信度：%s\n- 领域/类别：%s / %s\n",
			markdownInline(f.Status), markdownInline(f.Severity), markdownInline(f.Confidence), markdownInline(f.Domain), markdownInline(f.Category))
		if f.CWEID != "" { fmt.Fprintf(&b, "- CWE：%s\n", markdownInline(f.CWEID)) }
		fmt.Fprintf(&b, "\n**描述**\n\n%s\n\n**AI 判断依据**\n\n%s\n\n**影响**\n\n%s\n\n**修复建议**\n\n%s\n\n",
			markdownParagraph(f.Description), markdownParagraph(f.Reasoning), markdownParagraph(f.Impact), markdownParagraph(f.Remediation))
		b.WriteString("**关联 Evidence**\n\n")
		if len(f.Evidence) == 0 { b.WriteString("- 无关联 Evidence。\n") }
		for _, e := range f.Evidence {
			fmt.Fprintf(&b, "- Evidence ID：%s；%s（%s，SHA-256：%s，完整性：%s，脱敏：%s）\n",
				markdownInline(e.ID), markdownInline(e.Title), markdownInline(e.SourceType), markdownInline(e.ContentHash),
				markdownInline(e.IntegrityState), markdownInline(e.RedactionState))
		}
		b.WriteString("\n")
	}
	b.WriteString("## 执行任务状态\n\n")
	if len(s.TaskSummary) == 0 { b.WriteString("快照中没有 Task 记录。\n\n") } else {
		b.WriteString("| 状态 | 数量 |\n|---|---:|\n")
		for _, item := range s.TaskSummary { fmt.Fprintf(&b, "| %s | %d |\n", markdownCell(item.Status), item.Count) }
		b.WriteString("\n")
	}
	b.WriteString("## 限制与未完成事项\n\n")
	if len(document.Limitations) == 0 { b.WriteString("- 本快照未记录上述 Coverage 阻塞/未测状态；仍应结合 Evidence、授权范围和测试边界解读。\n") }
	for _, item := range document.Limitations { fmt.Fprintf(&b, "- %s\n", markdownInline(item)) }
	b.WriteString("\n## 结论边界\n\n本报告反映生成时点的不可变数据快照。后续测试、修复或状态变化不会回写此版本。工具输出或候选 Finding 不会自动升级为已确认漏洞。\n")
	return b.String()
}

const htmlReportTemplate = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Snapshot.Report.Title}}</title>
<style>
:root{color-scheme:light}body{font-family:system-ui,-apple-system,"Microsoft YaHei",sans-serif;max-width:1100px;margin:0 auto;padding:36px 24px;color:#18212f;line-height:1.65}h1,h2,h3{line-height:1.3}header{border-bottom:1px solid #d9e0e8;padding-bottom:20px;margin-bottom:28px}.meta{color:#526173;font-size:14px}.summary{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px}.metric{border:1px solid #d9e0e8;border-radius:8px;padding:14px}.metric strong{display:block;font-size:24px}table{border-collapse:collapse;width:100%;margin:14px 0 28px;font-size:14px}th,td{border:1px solid #d9e0e8;padding:8px;text-align:left;vertical-align:top}th{background:#f2f5f8}section{margin:28px 0;break-inside:avoid}.finding{border:1px solid #d9e0e8;border-radius:8px;padding:16px;margin:16px 0}.muted{color:#526173}.warning{border-left:3px solid #b7791f;padding:8px 12px;background:#fff9eb}@media print{body{padding:0}.finding,section{break-inside:avoid}}
</style>
</head>
<body>
<header><h1>{{.Snapshot.Report.Title}}</h1><div class="meta">项目：{{.Snapshot.Project.Name}} · 报告类型：{{.Snapshot.Report.ReportType}} · 生成时间：{{.Snapshot.GeneratedAt}}</div><div class="meta">Snapshot：{{.Snapshot.ID}} · 项目事件序号：{{.Snapshot.SourceProjectSeq}}</div></header>
<section><h2>执行摘要</h2><div class="summary"><div class="metric"><strong>{{.ConfirmedFindings}}</strong>已确认 Finding</div><div class="metric"><strong>{{.CandidateFindings}}</strong>候选/待复核 Finding</div><div class="metric"><strong>{{printf "%.1f" .CoverageSummary.CompletionRate}}%</strong>Coverage 完成率</div></div><p>本报告仅反映所列快照和证据支持的结果。未测试、受阻或未验证项目不会被描述为已通过。</p></section>
<section><h2>AI 辅助分析</h2>
{{if eq .Narrative.Status "GENERATED"}}
<h3>执行摘要</h3><p>{{.Narrative.ExecutiveSummary.Text}}</p>
<p class="muted">来源：{{range .Narrative.ExecutiveSummary.FindingIDs}}Finding {{.}} {{end}}{{range .Narrative.ExecutiveSummary.EvidenceIDs}}Evidence {{.}} {{end}}{{range .Narrative.ExecutiveSummary.CoverageIDs}}Coverage {{.}} {{end}}</p>
{{if .Narrative.RiskAnalysis}}<h3>风险分析</h3><ul>{{range .Narrative.RiskAnalysis}}<li>{{.Text}}<div class="muted">来源：{{range .FindingIDs}}Finding {{.}} {{end}}{{range .EvidenceIDs}}Evidence {{.}} {{end}}{{range .CoverageIDs}}Coverage {{.}} {{end}}</div></li>{{end}}</ul>{{end}}
{{if .Narrative.PriorityActions}}<h3>优先行动建议</h3><ol>{{range .Narrative.PriorityActions}}<li>{{.Text}}<div class="muted">来源：{{range .FindingIDs}}Finding {{.}} {{end}}{{range .EvidenceIDs}}Evidence {{.}} {{end}}{{range .CoverageIDs}}Coverage {{.}} {{end}}</div></li>{{end}}</ol>{{end}}
<p class="muted">叙述模型：{{.Narrative.ModelName}}（{{.Narrative.ModelID}}） · 调用：{{.Narrative.InvocationID}}</p>
{{else}}<p class="warning">{{.Narrative.StatusMessage}}（状态：{{.Narrative.Status}}）</p>{{end}}
</section>
<section><h2>测试范围</h2>{{if .Snapshot.Engagement}}<p>测试活动：{{.Snapshot.Engagement.Name}}（{{.Snapshot.Engagement.Status}}）</p><p>领域：{{range $i,$v := .Snapshot.Engagement.Domains}}{{if $i}}、{{end}}{{$v}}{{end}}</p>{{else}}<p>项目级快照</p>{{end}}<h3>授权范围</h3><ul>{{range .Snapshot.AuthorizationScope}}<li>{{.Action}} {{.TargetType}}：{{.TargetValue}}</li>{{else}}<li>未记录授权 Scope。</li>{{end}}</ul></section>
<section><h2>资产</h2><table><thead><tr><th>名称</th><th>领域</th><th>类型</th><th>授权状态</th><th>重要性</th></tr></thead><tbody>{{range .Snapshot.Assets}}<tr><td>{{.Name}}</td><td>{{.Domain}}</td><td>{{.AssetType}}</td><td>{{.AuthorizationStatus}}</td><td>{{.Criticality}}</td></tr>{{else}}<tr><td colspan="5">快照中没有资产记录。</td></tr>{{end}}</tbody></table></section>
<section><h2>Coverage 矩阵</h2><p>总计 {{.CoverageSummary.Total}} 项；完成率 {{printf "%.1f" .CoverageSummary.CompletionRate}}%。</p><table><thead><tr><th>Coverage ID</th><th>领域</th><th>测试维度</th><th>状态</th><th>优先级</th><th>阻塞/适用说明</th></tr></thead><tbody>{{range .Snapshot.Coverage}}<tr><td>{{.ID}}</td><td>{{.Domain}}</td><td>{{.TestDimension}}</td><td>{{.Status}}</td><td>{{.Priority}}</td><td>{{if .BlockerReason}}{{.BlockerReason}}{{else if .ApplicabilityReason}}{{.ApplicabilityReason}}{{else}}{{.Description}}{{end}}</td></tr>{{else}}<tr><td colspan="6">没有 Coverage 记录。</td></tr>{{end}}</tbody></table></section>
<section><h2>Evidence 索引</h2><table><thead><tr><th>Evidence ID</th><th>标题</th><th>来源</th><th>内容类型</th><th>SHA-256</th><th>完整性</th><th>脱敏状态</th><th>采集时间</th></tr></thead><tbody>{{range .Snapshot.Evidence}}<tr><td>{{.ID}}</td><td>{{.Title}}</td><td>{{.SourceType}}</td><td>{{.ContentType}}</td><td>{{.ContentHash}}</td><td>{{.IntegrityState}}</td><td>{{.RedactionState}}</td><td>{{.CollectedAt}}</td></tr>{{else}}<tr><td colspan="8">快照中没有 Evidence 记录。</td></tr>{{end}}</tbody></table></section>
<section><h2>漏洞发现</h2>{{range $index,$f := .Snapshot.Findings}}<article class="finding"><h3>{{add $index 1}}. {{$f.Title}}</h3><p class="meta">Finding ID：{{$f.ID}} · 状态：{{$f.Status}} · 严重性：{{$f.Severity}} · 置信度：{{$f.Confidence}} · {{$f.Domain}} / {{$f.Category}}</p><h4>描述</h4><p>{{$f.Description}}</p><h4>AI 判断依据</h4><p>{{$f.Reasoning}}</p><h4>影响</h4><p>{{$f.Impact}}</p><h4>修复建议</h4><p>{{$f.Remediation}}</p><h4>关联 Evidence</h4><ul>{{range $f.Evidence}}<li>Evidence ID：{{.ID}} · {{.Title}}（{{.SourceType}}，SHA-256 {{.ContentHash}}，完整性 {{.IntegrityState}}，脱敏 {{.RedactionState}}）</li>{{else}}<li>无关联 Evidence。</li>{{end}}</ul></article>{{else}}<p>快照中没有 Finding 记录；这不表示目标不存在漏洞。</p>{{end}}</section>
<section><h2>执行任务状态</h2><table><thead><tr><th>状态</th><th>数量</th></tr></thead><tbody>{{range .Snapshot.TaskSummary}}<tr><td>{{.Status}}</td><td>{{.Count}}</td></tr>{{else}}<tr><td colspan="2">快照中没有 Task 记录。</td></tr>{{end}}</tbody></table></section>
<section><h2>限制与未完成事项</h2><ul>{{range .Limitations}}<li class="warning">{{.}}</li>{{else}}<li>本快照未记录已知未测/阻塞状态；仍应结合 Evidence、授权范围和测试边界解读。</li>{{end}}</ul></section>
<section><h2>结论边界</h2><p>本报告反映生成时点的不可变数据快照。后续测试、修复或状态变化不会回写此版本。工具输出或候选 Finding 不会自动升级为已确认漏洞。</p></section>
</body></html>`

func renderHTML(document ReportDocument) ([]byte, error) {
	functions := template.FuncMap{"add": func(a, b int) int { return a+b }}
	tmpl, err := template.New("report").Funcs(functions).Parse(htmlReportTemplate)
	if err != nil { return nil, fmt.Errorf("parse report HTML template: %w", err) }
	var b bytes.Buffer
	if err := tmpl.Execute(&b, document); err != nil { return nil, fmt.Errorf("render report HTML: %w", err) }
	return b.Bytes(), nil
}

func markdownInline(value string) string {
	value = strings.ReplaceAll(value, "\\", "\\\\")
	value = strings.ReplaceAll(value, "|", "\\|")
	value = strings.ReplaceAll(value, "<", "&lt;")
	value = strings.ReplaceAll(value, ">", "&gt;")
	return strings.TrimSpace(strings.Join(strings.Fields(value), " "))
}

func markdownCell(value string) string { return markdownInline(value) }

func markdownParagraph(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	lines := strings.Split(value, "\n")
	for index, line := range lines { lines[index] = markdownInline(line) }
	return strings.TrimSpace(strings.Join(lines, "  \n"))
}

func safeReportFilename(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 0x4e00 && r <= 0x9fff:
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	result := strings.Trim(b.String(), "-_")
	if result == "" { result = "guiche-report" }
	if len([]byte(result)) > 96 {
		for len([]byte(result)) > 96 { _, size := utf8.DecodeLastRuneInString(result); result = result[:len(result)-size] }
	}
	return result
}

func firstNonEmpty(values ...string) string {
	for _, value := range values { if strings.TrimSpace(value) != "" { return value } }
	return ""
}

func sortSnapshot(snapshot *ReportSnapshot) {
	sort.Slice(snapshot.Assets, func(i,j int) bool { return snapshot.Assets[i].ID < snapshot.Assets[j].ID })
	sort.Slice(snapshot.Findings, func(i,j int) bool { return snapshot.Findings[i].ID < snapshot.Findings[j].ID })
	sort.Slice(snapshot.Coverage, func(i,j int) bool { return snapshot.Coverage[i].ID < snapshot.Coverage[j].ID })
	sort.Slice(snapshot.AuthorizationScope, func(i,j int) bool {
		a,b := snapshot.AuthorizationScope[i],snapshot.AuthorizationScope[j]
		if a.TargetType != b.TargetType { return a.TargetType < b.TargetType }
		if a.TargetValue != b.TargetValue { return a.TargetValue < b.TargetValue }
		return a.Action < b.Action
	})
	sort.Slice(snapshot.TaskSummary, func(i,j int) bool { return snapshot.TaskSummary[i].Status < snapshot.TaskSummary[j].Status })
}

