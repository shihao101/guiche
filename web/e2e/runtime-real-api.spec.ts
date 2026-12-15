import { expect, test } from "@playwright/test";
import { readFile } from "node:fs/promises";

test.describe.configure({ mode: "serial" });

test("real API drives AI Commander planning, Agent execution, Tool Evidence and independent Finding Judge", async ({ page }) => {
  test.setTimeout(180_000);

  await page.goto("/");
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("e2e-password-strong-2026");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();

  await page.getByRole("button", { name: "测试任务" }).first().click();
  const projectCard = page.locator(".project-child-card").filter({ hasText: "Guiche Runtime E2E Project" });
  await expect(projectCard).toBeVisible({ timeout: 30_000 });
  await projectCard.click();
  await expect(page.getByLabel("启动测试任务所用的测试活动"))
    .toContainText("Guiche Runtime E2E Engagement", { timeout: 30_000 });

  const objective = "Review only the seeded OpenAPI schema Evidence within the active API authorization.";
  await page.getByLabel("测试目标与人工指令").fill(objective);
  await page.getByRole("button", { name: "提交 AI 测试任务" }).click();

  await expect(page.getByRole("status").filter({ hasText: "测试运行已提交" })).toBeVisible();
  const run = page.locator(".runtime-run-row").filter({ hasText: objective });
  await expect(run).toBeVisible({ timeout: 30_000 });
  await run.getByRole("button", { name: "运行详情" }).click();

  const plan = run.locator(".runtime-run-plan").filter({ hasText: "Authorized API schema assessment" });
  await expect(plan).toBeVisible({ timeout: 120_000 });
  await expect(run.locator(".runtime-run-task").filter({ hasText: "Review supplied OpenAPI schema" }))
    .toBeVisible({ timeout: 120_000 });
  await expect(run.locator(".runtime-run-agent").filter({ hasText: "API_SECURITY_SPECIALIST" }))
    .toBeVisible({ timeout: 120_000 });
  const delegation = run.locator(".runtime-run-delegation").filter({ hasText: "API_EVIDENCE_REVIEWER" }).first();
  await expect(delegation).toBeVisible({ timeout: 120_000 });
  await expect(delegation).toContainText("COMPLETED", { timeout: 120_000 });
  await expect(run.locator(".runtime-run-agent").filter({ hasText: "API_EVIDENCE_REVIEWER" }))
    .toBeVisible({ timeout: 120_000 });
  const collaborationTimeline = run.locator('section[aria-label="Agent 消息协作时间线"]');
  await expect(collaborationTimeline).toBeVisible();
  await expect(collaborationTimeline).toContainText("RESULT_READY", { timeout: 120_000 });
  await expect(collaborationTimeline).toContainText("ACKNOWLEDGED", { timeout: 120_000 });
  const resultMessage = collaborationTimeline.locator(".runtime-run-task").filter({ hasText: "RESULT_READY" });
  await resultMessage.locator("summary").click();
  await expect(resultMessage).toContainText("Independent API schema review completed.", { timeout: 120_000 });
  await expect(resultMessage).toContainText("REFERENCE_ONLY");
  await expect(run.locator(".runtime-run-checkpoint-history").first()).toContainText("检查点历史");

  const toolSection = run.locator(".runtime-run-detail-section").filter({ hasText: "工具执行明细" });
  await expect(toolSection).toContainText("api.schema_review", { timeout: 120_000 });
  await expect(toolSection).toContainText("COMPLETED", { timeout: 120_000 });

  const evidenceSection = run.locator(".runtime-run-detail-section").filter({ hasText: "Evidence 证据链" });
  await expect(evidenceSection.locator(".runtime-run-task").first()).toBeVisible({ timeout: 120_000 });
  await expect(evidenceSection).toContainText("SHA-256", { timeout: 120_000 });

  const findingSection = run.locator(".runtime-run-detail-section").filter({ hasText: "Finding 漏洞判断" });
  const candidateFinding = findingSection.locator(".runtime-run-task").filter({
    hasText: "API operation has no declared security requirement"
  });
  await expect(candidateFinding).toHaveCount(1, { timeout: 120_000 });
  await expect(candidateFinding.first()).toBeVisible({ timeout: 120_000 });
  await expect(findingSection).toContainText("The supplied OpenAPI schema does not prove", { timeout: 120_000 });

  const candidateFinding = findingSection.locator(".runtime-run-task").filter({ hasText: "API operation has no declared security requirement" });
  await candidateFinding.getByText("查看 Finding 关联的 Evidence 来源").click();
  await expect(candidateFinding).toContainText("Evidence 标题");

  const coverageSection = run.locator(".runtime-run-detail-section").filter({ hasText: "Coverage 覆盖状态" });
  await expect(coverageSection).toContainText("CANDIDATE_FOUND", { timeout: 120_000 });
  await expect(coverageSection).toContainText("BLOCKED", { timeout: 120_000 });

  const candidateCoverage = coverageSection.locator(".runtime-run-task").filter({ hasText: "CANDIDATE_FOUND" });
  await expect(candidateCoverage).toContainText("Evidence 标题");
  await expect(run).toContainText("已完成", { timeout: 60_000 });
});


test("real Activity SSE reconnects with Last-Event-ID and replays events missed during an interrupted stream", async ({ page, browser }) => {
  test.setTimeout(180_000);

  let streamProjectID = "";
  await page.route("**/events/stream*", async (route) => {
    const url = new URL(route.request().url());
    const match = url.pathname.match(/\/api\/v1\/projects\/([^/]+)\/events\/stream/);
    if (match) streamProjectID = match[1];
    url.pathname = "/__e2e_activity_proxy" + url.pathname;
    await route.continue({ url: url.toString() });
  });

  await page.goto("/");
  await page.evaluate(async () => {
    const response = await fetch("/__e2e_activity_proxy/__test/reset", { method: "POST" });
    if (!response.ok) throw new Error("Unable to reset the CI Activity fault proxy");
  });
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("e2e-password-strong-2026");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();

  const readProxyState = async () => page.evaluate(async () => {
    const response = await fetch("/__e2e_activity_proxy/__test/state", { cache: "no-store" });
    if (!response.ok) throw new Error("Unable to read the CI Activity fault proxy state");
    return await response.json() as {
      first_disconnect_done: boolean;
      first_event_id: string;
      reconnect_last_event_id: string;
      reconnect_count: number;
      reconnect_pending: boolean;
    };
  });

  await page.getByRole("button", { name: "Agent 运行" }).click();
  const timelineProject = page.locator(".project-child-card").filter({ hasText: "Guiche Runtime E2E Project" });
  await expect(timelineProject).toBeVisible({ timeout: 30_000 });
  await timelineProject.click();
  const timeline = page.getByRole("region", { name: "项目统一活动时间线" });
  await expect(timeline).toBeVisible();
  await expect.poll(() => streamProjectID).not.toBe("");
  const initialCount = await timeline.locator(".project-activity-event").count();

  const triggerContext = await browser.newContext();
  try {
    const triggerPage = await triggerContext.newPage();
    await triggerPage.goto(new URL("/", page.url()).toString());
    await expect(triggerPage.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
    await triggerPage.getByLabel("用户名").fill("e2e-admin");
    await triggerPage.getByLabel("密码").fill("e2e-password-strong-2026");
    await triggerPage.getByLabel("图形验证码").fill("E2E2E");
    await triggerPage.getByRole("button", { name: /登录/ }).click();
    await expect(triggerPage.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();
    await triggerPage.getByRole("button", { name: "测试任务" }).first().click();
    const triggerProject = triggerPage.locator(".project-child-card").filter({ hasText: "Guiche Runtime E2E Project" });
    await expect(triggerProject).toBeVisible({ timeout: 30_000 });
    await triggerProject.click();
    await expect(triggerPage.getByLabel("启动测试任务所用的测试活动"))
      .toContainText("Guiche Runtime E2E Engagement", { timeout: 30_000 });
    const triggerObjective = "Generate live project activity while another browser verifies Last-Event-ID replay.";
    await triggerPage.getByLabel("测试目标与人工指令").fill(triggerObjective);
    await triggerPage.getByRole("button", { name: "提交 AI 测试任务" }).click();
    await expect(triggerPage.getByRole("status").filter({ hasText: "测试运行已提交" })).toBeVisible();
    const triggerRun = triggerPage.locator(".runtime-run-row").filter({ hasText: triggerObjective });
    await expect(triggerRun).toBeVisible({ timeout: 30_000 });

    await expect.poll(async () => timeline.locator(".project-activity-event").count(), { timeout: 30_000 })
      .toBeGreaterThan(initialCount);
    await expect.poll(async () => (await readProxyState()).first_disconnect_done, { timeout: 30_000 })
      .toBe(true);

    const disconnectedState = await readProxyState();
    expect(disconnectedState.first_event_id).not.toBe("");
    await expect(timeline.locator(".project-activity-state")).toHaveText("重连中", { timeout: 10_000 });
    await expect.poll(async () => (await readProxyState()).reconnect_count, { timeout: 30_000 })
      .toBeGreaterThan(0);

    // The proxy deliberately delays the resumed upstream stream for three
    // seconds. Query the real REST replay during that gap to prove that later
    // Activity rows were committed while the EventSource connection was cut.
    const reconnectState = await readProxyState();
    expect(reconnectState.reconnect_last_event_ids, JSON.stringify({
      first_event_id: disconnectedState.first_event_id,
      reconnect_last_event_ids: reconnectState.reconnect_last_event_ids
    })).toContain(disconnectedState.first_event_id);
    expect(reconnectState.reconnect_count).toBeGreaterThan(0);
    const missedSequences = await page.evaluate(async ({ projectID, after }) => {
      const response = await fetch(
        "/api/v1/projects/" + encodeURIComponent(projectID) + "/events?after=" +
          encodeURIComponent(after) + "&limit=100",
        { credentials: "same-origin", cache: "no-store" },
      );
      if (!response.ok) throw new Error("Unable to inspect Activity committed during the disconnect");
      const payload = await response.json();
      return (payload.data?.items ?? []).map((item: { sequence: number }) => item.sequence);
    }, { projectID: streamProjectID, after: disconnectedState.first_event_id });
    expect(missedSequences.length).toBeGreaterThan(0);

    const expectedReplayLabels = missedSequences.map((sequence) => "#" + sequence);
    await expect(timeline.locator(".project-activity-state")).toHaveText("实时连接", { timeout: 30_000 });
    await expect.poll(async () => timeline.locator(".project-activity-event code").allTextContents(), { timeout: 30_000 })
      .toEqual(expect.arrayContaining(expectedReplayLabels));

    const sequenceLabels = await timeline.locator(".project-activity-event code").allTextContents();
    const sequences = sequenceLabels.map((value) => Number(value.replace("#", "")));
    expect(sequences.every(Number.isSafeInteger)).toBeTruthy();
    expect(new Set(sequences).size).toBe(sequences.length);
    await expect(triggerRun).toContainText("已完成", { timeout: 120_000 });
  } finally {
    await triggerContext.close();
  }
});


test("real report worker freezes source data and browser downloads verified Markdown and HTML artifacts", async ({ page }) => {
  test.setTimeout(180_000);

  await page.goto("/");
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("e2e-password-strong-2026");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();

  await page.getByRole("button", { name: "报告交付" }).first().click();
  const projectCard = page.locator(".project-child-card").filter({ hasText: "Guiche Runtime E2E Project" });
  await expect(projectCard).toBeVisible({ timeout: 30_000 });
  await projectCard.click();

  const manager = page.getByRole("region", { name: "报告与交付物管理" });
  await expect(manager).toBeVisible();
  const title = "Guiche Runtime E2E Source-Traceable Report";
  await manager.locator("#report-title").fill(title);
  await manager.getByRole("button", { name: "创建报告" }).click();
  const reportRow = manager.locator(".report-list-item").filter({ hasText: title });
  await expect(reportRow).toBeVisible({ timeout: 30_000 });
  await expect(reportRow).toContainText("项目报告");

  await manager.getByRole("button", { name: "生成 Markdown + HTML" }).click();
  await expect(manager.locator(".report-job-state")).toContainText("COMPLETED", { timeout: 120_000 });
  const artifactRows = manager.locator(".report-artifact-row");
  await expect(artifactRows).toHaveCount(2, { timeout: 30_000 });

  for (const format of ["MARKDOWN", "HTML"]) {
    const artifactRow = artifactRows.filter({ hasText: format });
    await expect(artifactRow).toBeVisible();
    const downloadPromise = page.waitForEvent("download");
    await artifactRow.getByRole("button", { name: "下载" }).click();
    const download = await downloadPromise;
    expect(download.suggestedFilename().toLowerCase().endsWith(format === "MARKDOWN" ? ".md" : ".html")).toBeTruthy();
    const content = await readFile(await download.path(), "utf8");
    expect(content).toContain(title);
    expect(content).toContain("API operation has no declared security requirement");
    expect(content).toContain("SHA-256");
    expect(content).toContain("Evidence");
    expect(content).toContain("Coverage");
    expect(content).toContain("AI 辅助分析");
    expect(content).toContain("快照记录了一个需要独立复核");
    expect(content).toContain("叙述模型");
  }
});
