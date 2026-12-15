import { expect, test } from "@playwright/test";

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

  const toolSection = run.locator(".runtime-run-detail-section").filter({ hasText: "工具执行明细" });
  await expect(toolSection).toContainText("api.schema_review", { timeout: 120_000 });
  await expect(toolSection).toContainText("COMPLETED", { timeout: 120_000 });

  const evidenceSection = run.locator(".runtime-run-detail-section").filter({ hasText: "Evidence 证据链" });
  await expect(evidenceSection.locator(".runtime-run-task").first()).toBeVisible({ timeout: 120_000 });
  await expect(evidenceSection).toContainText("SHA-256", { timeout: 120_000 });

  const findingSection = run.locator(".runtime-run-detail-section").filter({ hasText: "Finding 漏洞判断" });
  await expect(findingSection.locator(".runtime-run-task").filter({
    hasText: "API operation has no declared security requirement"
  })).toBeVisible({ timeout: 120_000 });
  await expect(findingSection).toContainText("The supplied OpenAPI schema does not prove", { timeout: 120_000 });

  const coverageSection = run.locator(".runtime-run-detail-section").filter({ hasText: "Coverage 覆盖状态" });
  await expect(coverageSection).toContainText("CANDIDATE_FOUND", { timeout: 120_000 });
  await expect(coverageSection).toContainText("BLOCKED", { timeout: 120_000 });
  await expect(run).toContainText("已完成", { timeout: 60_000 });
});


test("real Activity SSE reconnects with Last-Event-ID and replays events missed during a network interruption", async ({ page, browser }) => {
  test.setTimeout(180_000);

  await page.goto("/");
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("e2e-password-strong-2026");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();

  let reconnectLastEventID = "";
  await page.route("**/api/v1/projects/*/events/stream*", async (route) => {
    const lastEventID = route.request().headers()["last-event-id"];
    if (lastEventID) reconnectLastEventID = lastEventID;
    await route.continue();
  });

  await page.getByRole("button", { name: "Agent 运行" }).click();
  const timelineProject = page.locator(".project-child-card").filter({ hasText: "Guiche Runtime E2E Project" });
  await expect(timelineProject).toBeVisible({ timeout: 30_000 });
  await timelineProject.click();
  const timeline = page.getByRole("region", { name: "项目统一活动时间线" });
  await expect(timeline).toBeVisible();
  await expect(timeline.locator(".project-activity-state")).toHaveText("实时连接", { timeout: 30_000 });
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
    await triggerPage.getByLabel("测试目标与人工指令")
      .fill("Generate live project activity while another browser is testing SSE reconnection.");
    await triggerPage.getByRole("button", { name: "提交 AI 测试任务" }).click();
    await expect(triggerPage.getByRole("status").filter({ hasText: "测试运行已提交" })).toBeVisible();

    await expect.poll(async () => timeline.locator(".project-activity-event").count(), { timeout: 30_000 })
      .toBeGreaterThan(initialCount);

    // The EventSource has received a live event. Interrupt the browser network
    // while the real Worker continues producing later events in PostgreSQL.
    await page.context().setOffline(true);
    await expect(timeline.locator(".project-activity-state")).toHaveText("重连中", { timeout: 10_000 });
    await page.waitForTimeout(2_000);
    const countBeforeResume = await timeline.locator(".project-activity-event").count();
    await page.context().setOffline(false);

    await expect.poll(() => reconnectLastEventID, { timeout: 30_000 }).not.toBe("");
    await expect(timeline.locator(".project-activity-state")).toHaveText("实时连接", { timeout: 30_000 });
    await expect.poll(async () => timeline.locator(".project-activity-event").count(), { timeout: 30_000 })
      .toBeGreaterThan(countBeforeResume);

    const sequenceLabels = await timeline.locator(".project-activity-event code").allTextContents();
    const sequences = sequenceLabels.map((value) => Number(value.replace("#", "")));
    expect(sequences.every(Number.isSafeInteger)).toBeTruthy();
    expect(new Set(sequences).size).toBe(sequences.length);
  } finally {
    await triggerContext.close();
  }
});
