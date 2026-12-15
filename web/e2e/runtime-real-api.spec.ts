import { expect, test } from "@playwright/test";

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
});
