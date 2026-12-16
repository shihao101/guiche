import { expect, test } from "@playwright/test";
import type { Page } from "@playwright/test";

const user = { id: "e2e-user-001", username: "e2e-admin", status: "ACTIVE" };
const captchaImage = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='160' height='56'%3E%3Crect width='160' height='56' fill='%23e5e7eb'/%3E%3Ctext x='18' y='38' font-size='28' fill='%23111827'%3EE2E2E%3C/text%3E%3C/svg%3E";

async function mockBackend(page: Page, failFirstLogin = false, runtimeSnapshotFixture = false) {
  let captchaRequests = 0;
  let loginRequests = 0;
  let projectSkillBindingEnabled = false;
  let projectSkillBindingUpdates = 0;
  let memoryCandidateDecision: string | null = null;
  const memoryReviewDecisions: string[] = [];
  let skillArchiveUploadCount = 0;
  let skillArchiveContentType = "";
  let skillArchiveBodyBytes = 0;
  let skillArchiveImported = false;
  await page.route("**/api/v1/**", async (route) => {
    const request = route.request();
    const pathname = new URL(request.url()).pathname;
    const normalizedPath = pathname.replace(/\/+$/, "");
    if (pathname === "/api/v1/auth/session") {
      await route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "AUTH_REQUIRED", message: "请登录" } }) });
      return;
    }
    if (pathname === "/api/v1/admin/skills" && request.method() === "POST") {
      await route.fulfill({ status: 201, contentType: "application/json", body: JSON.stringify({ data: {
        id: "40000000-0000-4000-8000-000000000009", name: "custom-zip-review", domain: "WEB",
        description: "Imported from an inert Skill ZIP package.", source_type: "USER_GLOBAL",
        trust_level: "T3", status: "DISABLED", version: "1.0.0", validator_status: "VALID",
        content_hash: "c".repeat(64), resource_count: 2
      } }) });
      return;
    }
    if (pathname === "/api/v1/admin/skills/archive" && request.method() === "POST") {
      skillArchiveUploadCount++;
      skillArchiveContentType = request.headers()["content-type"] ?? "";
      skillArchiveBodyBytes = request.postDataBuffer()?.byteLength ?? 0;
      skillArchiveImported = true;
      await route.fulfill({ status: 201, contentType: "application/json", body: JSON.stringify({ data: {
        id: "40000000-0000-4000-8000-000000000009", name: "custom-zip-review", domain: "WEB",
        description: "Imported from an inert Skill ZIP package.", source_type: "USER_GLOBAL",
        trust_level: "T3", status: "DISABLED", version: "1.0.0", validator_status: "VALID",
        content_hash: "c".repeat(64), resource_count: 2
      } }) });
      return;
    }
    if (pathname === "/api/v1/admin/skills/40000000-0000-4000-8000-000000000009/versions" && request.method() === "GET") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "41000000-0000-4000-8000-000000000009", version: "1.0.0", validator_status: "VALID",
          content_hash: "c".repeat(64), resource_count: 2, created_at: "2026-12-16T08:00:00Z" }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/skills/40000000-0000-4000-8000-000000000009/versions/41000000-0000-4000-8000-000000000009/files" && request.method() === "GET") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { relative_path: "references/authentication.md", resource_type: "REFERENCE", media_type: "text/markdown", size_bytes: 72, content_hash: "d".repeat(64) },
        { relative_path: "scripts/review.py", resource_type: "SCRIPT", media_type: "text/x-python", size_bytes: 38, content_hash: "e".repeat(64) }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/skills") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "40000000-0000-4000-8000-000000000001", name: "custom-project-review", domain: "WEB", description: "Project-scoped review guidance.", source_type: "USER_GLOBAL", trust_level: "T3", status: "ACTIVE", version: "1.0.0", validator_status: "VALID", content_hash: "a".repeat(64) },
        ...(skillArchiveImported ? [{ id:"40000000-0000-4000-8000-000000000009", name:"custom-zip-review", domain:"WEB", description:"Imported from an inert Skill ZIP package.", source_type:"USER_GLOBAL", trust_level:"T3", status:"DISABLED", version:"1.0.0", validator_status:"VALID", content_hash:"c".repeat(64), resource_count:2 }] : [])
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/skills/limits") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: {
        max_skill_file_bytes: 0,
        max_skill_context_bytes: 0,
        max_skill_archive_bytes: 0,
        max_skill_unpacked_bytes: 0,
        max_skills_per_agent: 0,
        max_skill_files: 0,
        max_skill_path_depth: 0,
        zero_means_unlimited: true
      } }) });
      return;
    }
    if (pathname === "/api/v1/admin/agent-profiles") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [] } }) });
      return;
    }
    if (pathname === "/api/v1/workspaces") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "50000000-0000-4000-8000-000000000001", name: "E2E Workspace", status: "ACTIVE" }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/projects") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "50000000-0000-4000-8000-000000000002", workspace_id: "50000000-0000-4000-8000-000000000001", name: "E2E Project" }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/projects/50000000-0000-4000-8000-000000000002/memory" && request.method() === "GET") {
      const candidateMemory = {
        id: "b1000000-0000-4000-8000-000000000001",
        scope_type: "PROJECT", scope_id: "50000000-0000-4000-8000-000000000002",
        project_id: "50000000-0000-4000-8000-000000000002",
        memory_type: "PROJECT_CONTEXT", title: "E2E candidate memory",
        content: "The project uses a documented authentication boundary.",
        source_type: "LLM_SUMMARY", source_reference: "run:e2e-memory",
        confidence: 0.82, trust_level: "T4",
        status: memoryCandidateDecision === "APPROVED" ? "ACTIVE" : "CANDIDATE",
        version: memoryCandidateDecision === "APPROVED" ? 2 : 1,
        created_at: "2026-12-16T08:00:00Z", updated_at: "2026-12-16T08:00:00Z"
      };
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: {
        items: [
          { ...candidateMemory, id: "b1000000-0000-4000-8000-000000000002", title: "Existing project memory", status: "ACTIVE", version: 1 },
          ...(memoryCandidateDecision === "APPROVED" ? [candidateMemory] : [])
        ],
        pending_candidates: memoryCandidateDecision === null ? [{
          id: "c1000000-0000-4000-8000-000000000001",
          reason: "Preserve a reusable project-level observation after evidence review.",
          review_status: "PENDING",
          created_at: "2026-12-16T08:00:00Z",
          memory: candidateMemory
        }] : []
      } }) });
      return;
    }
    if (pathname === "/api/v1/projects/50000000-0000-4000-8000-000000000002/memory/candidates/c1000000-0000-4000-8000-000000000001/review" && request.method() === "POST") {
      const input = request.postDataJSON() as { decision: string; reason?: string };
      memoryCandidateDecision = input.decision;
      memoryReviewDecisions.push(input.decision);
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { decision: input.decision } }) });
      return;
    }
    if (runtimeSnapshotFixture && normalizedPath.startsWith("/api/v1/projects/") && normalizedPath.endsWith("/runs") && request.method() === "GET") {
      console.log("[runtime-fixture] intercepted Run list", normalizedPath);
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "60000000-0000-4000-8000-000000000001", project_id: "50000000-0000-4000-8000-000000000002",
          engagement_id: "50000000-0000-4000-8000-000000000003", owner_user_id: user.id, source_type: "USER_COMMAND",
          status: "SUCCEEDED", objective: "E2E Agent collaboration snapshot",
          created_at: "2026-12-15T12:00:00Z", updated_at: "2026-12-15T12:01:00Z" }
      ] } }) });
      return;
    }
    if (runtimeSnapshotFixture && normalizedPath.startsWith("/api/v1/projects/") && normalizedPath.includes("/runs/") && normalizedPath.endsWith("/execution") && request.method() === "GET") {
      console.log("[runtime-fixture] intercepted execution snapshot", normalizedPath);
      const createdAt = "2026-12-15T12:00:30Z";
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: {
        run_id: "60000000-0000-4000-8000-000000000001", plan_revisions: [], tasks: [],
        delegations: [{
          id: "c0000000-0000-4000-8000-000000000001",
          parent_agent_run_id: "70000000-0000-4000-8000-000000000001",
          child_agent_run_id: "70000000-0000-4000-8000-000000000002",
          parent_task_id: "80000000-0000-4000-8000-000000000001",
          child_task_id: "80000000-0000-4000-8000-000000000002",
          child_role: "GENERAL_EVIDENCE_ANALYST", depth: 1, status: "COMPLETED",
          objective: "Independently correlate the supplied API Evidence and report coverage gaps.",
          result_summary: { summary: "Independent Evidence review completed.", evidence_refs: ["evidence-1"] },
          created_at: "2026-12-15T12:00:20Z", completed_at: "2026-12-15T12:00:50Z"
        }],
        tool_runs: [], evidence: [], findings: [], coverage: [],
        agents: [{ id: "70000000-0000-4000-8000-000000000001", task_id: "80000000-0000-4000-8000-000000000001",
          task_title: "Review API Evidence", profile_name: "API_SECURITY_SPECIALIST", status: "COMPLETED", output_summary: {}, steps: [],
          checkpoints: [
            { id: "90000000-0000-4000-8000-000000000001", checkpoint_number: 1, checkpoint_type: "PRE_TOOL", state_hash: "a".repeat(64), current_turn: 1, current_step: 1, created_at: createdAt },
            { id: "90000000-0000-4000-8000-000000000002", checkpoint_number: 2, checkpoint_type: "POST_TOOL", state_hash: "b".repeat(64), current_turn: 2, current_step: 3, created_at: "2026-12-15T12:00:45Z" }
          ],
          latest_checkpoint: { id: "90000000-0000-4000-8000-000000000002", checkpoint_number: 2, checkpoint_type: "POST_TOOL", state_hash: "b".repeat(64), current_turn: 2, current_step: 3, created_at: "2026-12-15T12:00:45Z" }
        }, {
          id: "70000000-0000-4000-8000-000000000002", task_id: "80000000-0000-4000-8000-000000000002",
          task_title: "Independently correlate API Evidence", profile_name: "GENERAL_EVIDENCE_ANALYST",
          status: "COMPLETED", output_summary: { summary: "Independent Evidence review completed." }, steps: [], checkpoints: []
        }],
        messages: [{ id: "a0000000-0000-4000-8000-000000000001", sender_agent_run_id: "70000000-0000-4000-8000-000000000001",
          sender_profile_name: "API_SECURITY_SPECIALIST", receiver_agent_run_id: "70000000-0000-4000-8000-000000000002",
          receiver_profile_name: "GENERAL_EVIDENCE_ANALYST", message_type: "RESULT_READY", correlation_id: "b0000000-0000-4000-8000-000000000001",
          delegation_id: "c0000000-0000-4000-8000-000000000001",
          content_schema: "agent_message_v1", content: { summary: "Independent review is ready", evidence_refs: ["evidence-1"] },
          trust_classification: { claims: "UNVERIFIED", evidence_references: "REFERENCE_ONLY" }, status: "ACKNOWLEDGED",
          attempts: 1, created_at: createdAt, acknowledged_at: "2026-12-15T12:00:40Z" }]
      } }) });
      return;
    }
    if (pathname === "/api/v1/admin/projects/50000000-0000-4000-8000-000000000002/skills" && request.method() === "GET") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { skill_id: "40000000-0000-4000-8000-000000000001", name: "custom-project-review", domain: "WEB", global_status: "ACTIVE", version: "1.0.0", content_hash: "a".repeat(64), enabled: projectSkillBindingEnabled },
        { skill_id: "40000000-0000-4000-8000-000000000003", name: "disabled-custom-skill", domain: "WEB", global_status: "DISABLED", version: "1.0.0", content_hash: "b".repeat(64), enabled: false }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/projects/50000000-0000-4000-8000-000000000002/skills/40000000-0000-4000-8000-000000000001" && request.method() === "PUT") {
      const input = request.postDataJSON();
      projectSkillBindingEnabled = input.enabled;
      projectSkillBindingUpdates++;
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { enabled: projectSkillBindingEnabled } }) });
      return;
    }
    if (pathname === "/api/v1/auth/captcha") {
      captchaRequests++;
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { captcha_id: `captcha-${captchaRequests}`, image_url: captchaImage, expires_at: new Date(Date.now() + 300_000).toISOString() } }) });
      return;
    }
    if (pathname === "/api/v1/auth/login") {
      loginRequests++;
      if (failFirstLogin && loginRequests === 1) {
        await route.fulfill({ status: 401, contentType: "application/json", body: JSON.stringify({ error: { code: "INVALID_CREDENTIALS", message: "账号或验证码错误" } }) });
        return;
      }
      await route.fulfill({
        status: 200,
        contentType: "application/json",
        headers: { "set-cookie": "gq_csrf=e2e-csrf-token; Path=/; SameSite=Lax" },
        body: JSON.stringify({ data: { user } }),
      });
      return;
    }
    if (pathname === "/api/v1/auth/logout") {
      await route.fulfill({ status: 204, headers: { "set-cookie": "gq_csrf=; Path=/; Max-Age=0; SameSite=Lax" } });
      return;
    }
    if (pathname === "/api/v1/admin/workers") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { worker_id: "worker-e2e-agent-001", worker_type: "AGENT", hostname: "worker-node-a", process_id: 101, status: "HEALTHY", started_at: new Date().toISOString(), heartbeat_at: new Date().toISOString(), lease_expires_at: new Date(Date.now()+30000).toISOString(), restart_count: 1 },
        { worker_id: "worker-e2e-report-001", worker_type: "REPORT", hostname: "worker-node-b", process_id: 202, status: "STALE", started_at: new Date().toISOString(), heartbeat_at: new Date(Date.now()-60000).toISOString(), lease_expires_at: new Date(Date.now()-30000).toISOString(), restart_count: 0 }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/capabilities") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { capability_key: "api.schema_review", name: "API Schema Review", description: "Review an authorized OpenAPI or API schema artifact.", version: "1.0.0", effect_class: "READ_ONLY", risk_class: "R1", enabled: true, tool_key: "builtin.api.schema_review", tool_name: "Static Artifact Review", tool_category: "ANALYSIS", tool_version: "1.0.0", handler_available: true },
        { capability_key: "web.tcp_fingerprint", name: "TCP Service Fingerprint", description: "Identify services on explicitly authorized TCP targets.", version: "1.0.0", effect_class: "NETWORK_READ", risk_class: "R1", enabled: true, tool_key: "builtin.kali.tcp_fingerprint", tool_name: "Kali TCP Fingerprint", tool_category: "NETWORK", tool_version: "1.0.0", handler_available: false }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/tools") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "20000000-0000-4000-8000-000000000001", tool_key: "builtin.kali.nmap_tcp_fingerprint", name: "Kali TCP Fingerprint", description: "Digest-pinned Kali network fingerprint tool.", category: "NETWORK", enabled: true, version_id: "20000000-0000-4000-8000-000000000002", version: "1.0.0", image_reference: "registry.example/guiche/kali@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", image_digest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", version_status: "ACTIVE", effect_class: "NETWORK_READ", risk_class: "R1" }
      ] } }) });
      return;
    }
    if (pathname === "/api/v1/admin/tool-deployments") {
      await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [
        { id: "30000000-0000-4000-8000-000000000001", tool_id: "20000000-0000-4000-8000-000000000001", tool_key: "builtin.kali.nmap_tcp_fingerprint", tool_name: "Kali TCP Fingerprint", tool_version_id: "20000000-0000-4000-8000-000000000002", version: "1.0.0", status: "HEALTHCHECKING", image_digest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", last_error: "", updated_at: new Date().toISOString() }
      ] } }) });
      return;
    }
    await route.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ data: { items: [] } }) });
  });
  return {
    captchaRequests: () => captchaRequests,
    loginRequests: () => loginRequests,
    projectSkillBindingUpdates: () => projectSkillBindingUpdates,
    memoryReviewDecisions: () => [...memoryReviewDecisions],
    skillArchiveUpload: () => ({ count: skillArchiveUploadCount, contentType: skillArchiveContentType, bodyBytes: skillArchiveBodyBytes }),
  };
}

test("login, AI command-center navigation, workspace drawer, theme and logout", async ({ page }) => {
  await mockBackend(page);
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await expect(page.getByRole("button", { name: /登录/ })).toBeDisabled();

  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();

  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();
  await page.getByRole("button", { name: "AI 对话控制台" }).click();
  await expect(page.getByText("AI 对话控制台").first()).toBeVisible();
  await page.getByRole("button", { name: "工作台" }).click();
  await page.getByLabel("工作台 AI 指令").fill("请分析当前项目中尚未覆盖的 API 身份认证边界。");
  await page.getByRole("button", { name: "进入对话控制台" }).click();
  await expect(page.getByLabel("人工指令输入框")).toHaveValue("请分析当前项目中尚未覆盖的 API 身份认证边界。");

  await page.getByRole("button", { name: "切换到深色主题" }).click();
  await expect(page.getByRole("button", { name: "切换到浅色主题" })).toBeVisible();
  const loginAndWorkspaceTheme = await page.locator(".app-shell").evaluate(element => getComputedStyle(element).backgroundColor);
  expect(loginAndWorkspaceTheme).not.toBe("");

  await page.getByRole("button", { name: "工作台" }).click();
  await page.getByRole("button", { name: /查看项目工作区/ }).click();
  await expect(page.getByRole("heading", { name: "项目工作区快捷入口" })).toBeVisible();
  await page.getByRole("button", { name: "工具与能力" }).click();
  await expect(page.getByRole("heading", { name: "工具与能力管理" })).toBeVisible();
  await expect(page.getByText("API Schema Review")).toBeVisible();
  await expect(page.getByText("当前 API 实例无执行 Handler")).toBeVisible();
  await page.getByLabel("搜索 Capability / Tool").fill("api.schema_review");
  await expect(page.getByText("API Schema Review")).toBeVisible();
  await expect(page.getByText("Kali TCP Fingerprint")).toHaveCount(0);
  await page.getByLabel("搜索 Capability / Tool").fill("");
  const healthcheckingTool = page.locator(".capability-card").filter({ hasText: "builtin.kali.nmap_tcp_fingerprint" });
  const healthcheckingButton = healthcheckingTool.getByRole("button", { name: "Executor 健康检查中…" });
  await expect(healthcheckingButton).toBeVisible();
  await expect(healthcheckingButton).toBeDisabled();

  await page.getByRole("button", { name: "系统管理" }).click();
  await expect(page.getByRole("heading", { name: "Worker 实例与生命周期" })).toBeVisible();
  await expect(page.getByText("worker-node-a")).toBeVisible();
  await expect(page.getByText("健康", { exact: true })).toBeVisible();
  await expect(page.getByText("心跳过期", { exact: true })).toBeVisible();

  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await expect(page.locator(".login-shell")).toHaveClass(/theme-dark/);
  const loginBackground = await page.locator(".login-shell").evaluate(element => getComputedStyle(element).backgroundColor);
  expect(loginBackground).toBe("rgb(17, 24, 39)");
});

test("Skill ZIP upload stores inert resources and exposes version inventory", async ({ page }) => {
  const backend = await mockBackend(page);
  await page.goto("/");
  await expect(page.locator("html")).toHaveAttribute("data-theme", /^(light|dark)$/);
  const loginSurface = await page.locator(".login-shell").evaluate((element) => getComputedStyle(element).backgroundColor);
  const documentSurface = await page.locator("body").evaluate((element) => getComputedStyle(element).backgroundColor);
  expect(documentSurface).toBe(loginSurface);
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();

  await page.getByRole("button", { name: "技能管理" }).click();
  await expect(page.getByRole("heading", { name: "Skill 管理" })).toBeVisible();
  await page.getByLabel("Skill ZIP 文件").setInputFiles({
    name: "custom-zip-review.zip",
    mimeType: "application/zip",
    buffer: Buffer.from("synthetic ZIP browser upload fixture")
  });
  await page.getByRole("button", { name: "校验并导入 ZIP" }).click();
  await expect(page.getByRole("status")).toContainText("Skill ZIP 已校验");
  expect(backend.skillArchiveUpload()).toMatchObject({ count: 1, bodyBytes: expect.any(Number) });
  expect(backend.skillArchiveUpload().bodyBytes).toBeGreaterThan(0);
  expect(backend.skillArchiveUpload().contentType).toContain("multipart/form-data");
  const importedSkill = page.locator(".capability-card").filter({ hasText: "custom-zip-review" });
  await expect(importedSkill).toContainText("已禁用");
  await importedSkill.getByRole("button", { name: "查看版本历史" }).click();
  await expect(importedSkill).toContainText("v1.0.0");
  await expect(importedSkill).toContainText("2 个资源文件");
  await importedSkill.getByRole("button", { name: "查看资源清单" }).click();
  await expect(importedSkill).toContainText("references/authentication.md");
  await expect(importedSkill).toContainText("scripts/review.py");
  await expect(importedSkill).toContainText("仅存储 · 未执行");
});

test("Project Memory relationships require an explanation and retain removal history", async ({ page }) => {
  await mockBackend(page);
  const projectID = "50000000-0000-4000-8000-000000000002";
  const relationshipRows: Array<Record<string, unknown>> = [];
  await page.route("**/api/v1/projects/*/memory**", async route => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    if (request.method() === "GET" && path === "/api/v1/projects/" + projectID + "/memory") {
      await route.fulfill({status:200,contentType:"application/json",body:JSON.stringify({data:{
        items:[
          {id:"50000000-0000-4000-8000-000000000001",scope_type:"PROJECT",scope_id:projectID,project_id:projectID,memory_type:"AUTHENTICATION",title:"Session ownership",content:"Sessions belong to one user context.",source_type:"USER_INPUT",source_reference:"user note",confidence:0.9,trust_level:"T2",status:"ACTIVE",version:1,metadata:{},created_at:"2026-12-16T08:00:00Z",updated_at:"2026-12-16T08:00:00Z"},
          {id:"50000000-0000-4000-8000-000000000002",scope_type:"PROJECT",scope_id:projectID,project_id:projectID,memory_type:"AUTHENTICATION",title:"Token rotation",content:"Tokens rotate after authentication changes.",source_type:"USER_INPUT",source_reference:"user note",confidence:0.8,trust_level:"T2",status:"ACTIVE",version:1,metadata:{},created_at:"2026-12-16T08:01:00Z",updated_at:"2026-12-16T08:01:00Z"}
        ],
        pending_candidates:[]
      }})});
      return;
    }
    const relationshipRead = path === "/api/v1/projects/" + projectID + "/memory/50000000-0000-4000-8000-000000000001/relationships";
    const relationshipCreate = path === "/api/v1/projects/" + projectID + "/memory/50000000-0000-4000-8000-000000000001/relationships" && request.method() === "POST";
    const statusUpdate = path === "/api/v1/projects/" + projectID + "/memory/relationships/60000000-0000-4000-8000-000000000001/status" && request.method() === "PATCH";
    if (relationshipCreate) {
      const body = request.postDataJSON() as Record<string,string>;
      relationshipRows.push({
        id:"60000000-0000-4000-8000-000000000001",project_id:projectID,
        source_memory_id:"50000000-0000-4000-8000-000000000001",source_title:"Session ownership",
        target_memory_id:body.target_memory_id,target_title:"Token rotation",
        relationship_type:body.relationship_type,reason:body.reason,status:"ACTIVE",
        created_by:"20000000-0000-4000-8000-000000000001",created_at:"2026-12-16T08:02:00Z",
        updated_at:"2026-12-16T08:02:00Z"
      });
      await route.fulfill({status:201,contentType:"application/json",body:JSON.stringify({data:relationshipRows[0]})});
      return;
    }
    if (statusUpdate) {
      const body = request.postDataJSON() as Record<string,string>;
      relationshipRows[0] = {...relationshipRows[0],status:body.status,change_reason:body.reason,updated_at:"2026-12-16T08:03:00Z"};
      await route.fulfill({status:200,contentType:"application/json",body:JSON.stringify({data:{relationship_id:"60000000-0000-4000-8000-000000000001",status:body.status}})});
      return;
    }
    if (relationshipRead) {
      await route.fulfill({status:200,contentType:"application/json",body:JSON.stringify({data:{items:relationshipRows}})});
      return;
    }
    await route.fallback();
  });

  await page.goto("/");
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", {name:/登录/}).click();
  await page.getByRole("button", {name:"记忆管理"}).click();
  await expect(page.getByRole("heading",{name:"分层记忆管理"})).toBeVisible();

  await page.locator("#memory-project-id").selectOption(projectID);
  // Project changes trigger the Memory read automatically; wait for the
  // selected project's records rather than clicking a removed manual-load action.
  await expect(page.getByText("Session ownership").first()).toBeVisible();
  await page.getByLabel("源记忆").selectOption("50000000-0000-4000-8000-000000000001");
  await page.getByLabel("目标记忆").selectOption("50000000-0000-4000-8000-000000000002");
  await page.getByLabel("关系类型").selectOption("SUPERSEDES");
  await page.getByLabel("建立关联原因").fill("The newer token rotation note supersedes the earlier session note.");
  await page.getByRole("button",{name:"建立关联"}).click();
  await expect(page.getByRole("status")).toContainText("关联已建立");
  await expect(page.getByText("SUPERSEDES · 有效", { exact: true })).toBeVisible();
  await page.getByLabel("移除原因").fill("The two notes were later shown to describe separate contexts.");
  await page.getByRole("button",{name:"移除关联"}).click();
  await expect(page.getByRole("status")).toContainText("关联已移除");
  await expect(page.getByText("SUPERSEDES · 已移除", { exact: true })).toBeVisible();
});

test("project Skill binding is an explicit project-scoped opt-in", async ({ page }) => {
  const backend = await mockBackend(page);
  await page.goto("/");
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();

  await page.getByRole("button", { name: "技能管理" }).click();
  await expect(page.getByRole("heading", { name: "Skill 管理" })).toBeVisible();
  await expect(page.getByLabel("目标项目")).toContainText("E2E Workspace / E2E Project");
  await page.getByRole("button", { name: "读取项目绑定" }).click();

  const activeSkill = page.locator(".skill-version-row").filter({ hasText: "custom-project-review" });
  await expect(activeSkill.getByRole("button", { name: "绑定到项目" })).toBeEnabled();
  const globallyDisabledSkill = page.locator(".skill-version-row").filter({ hasText: "disabled-custom-skill" });
  await expect(globallyDisabledSkill.getByRole("button", { name: "绑定到项目" })).toBeDisabled();

  await activeSkill.getByRole("button", { name: "绑定到项目" }).click();
  await expect(activeSkill.getByRole("button", { name: "解除项目绑定" })).toBeVisible();
  await expect(page.getByRole("status").filter({ hasText: "Skill 已绑定到当前项目" })).toBeVisible();
  expect(backend.projectSkillBindingUpdates()).toBe(1);

  await activeSkill.getByRole("button", { name: "解除项目绑定" }).click();
  await expect(activeSkill.getByRole("button", { name: "绑定到项目" })).toBeVisible();
  expect(backend.projectSkillBindingUpdates()).toBe(2);
});
test("Project Memory manager lists scoped records and reviews AI candidates", async ({ page }) => {
  const backend = await mockBackend(page);
  await page.goto("/");
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();

  await page.getByRole("button", { name: "记忆管理" }).click();
  await expect(page.getByRole("heading", { name: "分层记忆管理" })).toBeVisible();
  await expect(page.getByLabel("当前项目")).toContainText("E2E Workspace / E2E Project");
  const candidateCard = page.locator(".capability-card").filter({ hasText: "E2E candidate memory" }).first();
  await expect(candidateCard).toBeVisible();
  await expect(candidateCard).toContainText("待审核");
  await expect(candidateCard).toContainText("T4");
  await candidateCard.getByLabel("审核备注（可选）").fill("Reviewed against project context and retained as non-evidence Memory.");
  await candidateCard.getByRole("button", { name: "批准并启用" }).click();
  await expect(page.getByRole("status")).toContainText("候选记忆已批准");
  await expect(page.getByText("当前项目没有待审核记忆")).toBeVisible();
  const approvedCard = page.locator(".memory-record-list .capability-card").filter({ hasText: "E2E candidate memory" }).last();
  await expect(approvedCard).toContainText("已启用");
  expect(backend.memoryReviewDecisions()).toEqual(["APPROVED"]);
});

test("Runtime workspace renders Agent Message provenance and complete checkpoint history", async ({ page }) => {
  await mockBackend(page, false, true);
  await page.goto("/");
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();
  await page.evaluate(() => {
    const navigation = Array.from(document.querySelectorAll("button"))
      .find((button) => button.textContent?.includes("测试任务"));
    if (!navigation) throw new Error("测试任务 navigation button was not found");
    navigation.click();
  });
  const projectCard = page.locator(".project-child-card").filter({ hasText: "E2E Project" });
  await expect(projectCard).toBeVisible();
  await projectCard.click();
  await expect(page.getByText("最近运行")).toBeVisible();
  const run = page.locator(".runtime-run-row").filter({ hasText: "E2E Agent collaboration snapshot" });
  await expect(run).toBeVisible();
  await run.getByRole("button", { name: "运行详情" }).click();
  const messages = run.locator('section[aria-label="Agent 消息协作时间线"]');
  await expect(messages).toContainText("API_SECURITY_SPECIALIST");
  await expect(messages).toContainText("GENERAL_EVIDENCE_ANALYST");
  await expect(messages).toContainText("RESULT_READY");
  await expect(messages).toContainText("ACKNOWLEDGED");
  await expect(messages).toContainText("已确认");
  await expect(messages).toContainText("关联委派：c0000000-0000-4000-8000-000000000001");
  await messages.getByText("查看结构化消息与信任分类").click();
  await expect(messages).toContainText("Independent review is ready");
  await expect(messages).toContainText("UNVERIFIED");
  const delegations = run.locator(".runtime-run-delegation");
  await expect(delegations.first()).toContainText("GENERAL_EVIDENCE_ANALYST");
  await expect(delegations.first()).toContainText("Independently correlate the supplied API Evidence");
  await expect(delegations.first()).toContainText("COMPLETED");
  await expect(run.locator(".runtime-run-agent")).toHaveCount(2);
  await expect(run).toContainText("GENERAL_EVIDENCE_ANALYST");
  const checkpoints = run.locator(".runtime-run-checkpoint-history").first();
  await expect(checkpoints).toContainText("检查点历史（2）");
  await expect(checkpoints).toContainText("PRE_TOOL");
  await expect(checkpoints).toContainText("POST_TOOL");
});

test("failed login refreshes the one-time CAPTCHA before retry", async ({ page }) => {
  const backend = await mockBackend(page, true);
  await page.goto("/");
  await expect.poll(backend.captchaRequests).toBeGreaterThan(0);
  const initialCaptchaRequests = backend.captchaRequests();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("incorrect-password");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();

  await expect(page.getByRole("alert")).toContainText("账号或验证码错误");
  await expect.poll(backend.captchaRequests).toBe(initialCaptchaRequests + 1);
  await expect(page.getByLabel("图形验证码")).toHaveValue("");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByLabel("密码").fill("correct-horse-battery");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();
});


test("real PostgreSQL-backed Go API login, Skill lifecycle and Tool catalog", async ({ page }) => {
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("e2e-password-strong-2026");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();

  // The browser session must not be able to mutate Skill administration
  // without the session-bound CSRF token, even when authenticated.
  const csrfBypassStatus = await page.evaluate(async () => {
    const response = await fetch("/api/v1/admin/skills", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ document: "invalid" }),
    });
    return response.status;
  });
  expect(csrfBypassStatus).toBe(403);

  const toolInventoryResponse = await page.evaluate(async () => {
    const response = await fetch("/api/v1/admin/tools", { credentials: "same-origin" });
    return { status: response.status, payload: await response.json() };
  });
  expect(toolInventoryResponse.status).toBe(200);
  expect(toolInventoryResponse.payload.data.items.length).toBeGreaterThan(0);

  const skillLimitsResponse = await page.evaluate(async () => {
    const response = await fetch("/api/v1/admin/skills/limits", { credentials: "same-origin" });
    return { status: response.status, payload: await response.json() };
  });
  expect(skillLimitsResponse.status).toBe(200);
  expect(skillLimitsResponse.payload.data).toMatchObject({
    zero_means_unlimited: true
  });
  expect(typeof skillLimitsResponse.payload.data.max_skill_file_bytes).toBe("number");
  expect(typeof skillLimitsResponse.payload.data.max_skill_context_bytes).toBe("number");
  expect(typeof skillLimitsResponse.payload.data.max_skills_per_agent).toBe("number");

  await page.getByRole("button", { name: "技能管理" }).click();
  await expect(page.getByRole("heading", { name: "Skill 管理" })).toBeVisible();
  const invalidSkillDocument = `---
name: e2e-invalid-skill
description: This document must be rejected by the real Skill parser.
domain: UNKNOWN
capability: web.passive_surface_review
version: 1.0.0
---

# Invalid Skill
`;
  await page.getByLabel("Skill 文档").fill(invalidSkillDocument);
  await page.getByRole("button", { name: "校验并导入版本" }).click();
  await expect(page.getByRole("alert")).toBeVisible();

  const skillDocument = `---
name: e2e-browser-skill
description: Validate real API Skill import and lifecycle from a browser.
domain: WEB
capability: web.passive_surface_review
version: 1.0.0
---

# Browser E2E Skill

Use only explicitly authorized Evidence and preserve source references.
`;
  await page.getByLabel("Skill 文档").fill(skillDocument);
  await page.getByRole("button", { name: "校验并导入版本" }).click();
  await expect(page.getByRole("status")).toContainText("不可变版本");
  const skillCard = page.locator(".capability-card").filter({ hasText: "e2e-browser-skill" }).last();
  await expect(skillCard).toBeVisible();
  await skillCard.getByRole("button", { name: "启用 Skill" }).click();
  await expect(skillCard.getByText("已启用")).toBeVisible();
  const webProfile = page.locator(".capability-card").filter({ hasText: "WEB_SECURITY_SPECIALIST" });
  await webProfile.getByLabel(/允许的 Skill 名称/).fill("web-passive-surface-review, evidence-analysis, e2e-browser-skill");
  await webProfile.getByRole("button", { name: "保存白名单" }).click();
  await expect(page.getByRole("status")).toContainText("白名单已保存");
  await skillCard.getByRole("button", { name: "停用 Skill" }).click();
  await expect(skillCard.getByText("已禁用")).toBeVisible();
  const upgradedSkill = skillDocument.replace("version: 1.0.0", "version: 1.0.1").replace("# Browser E2E Skill", "# Browser E2E Skill v1.0.1");
  await page.getByLabel("Skill 文档").fill(upgradedSkill);
  await page.getByRole("button", { name: "校验并导入版本" }).click();
  await expect(page.getByRole("status")).toContainText("不可变版本");
  await skillCard.getByRole("button", { name: "查看版本历史" }).click();
  await expect(skillCard.getByText("v1.0.0", { exact: true })).toBeVisible();
  await expect(skillCard.getByText("v1.0.1", { exact: true })).toBeVisible();
  await skillCard.getByRole("button", { name: "回滚到此版本" }).click();
  await expect(page.getByRole("status")).toContainText("已切换到 v1.0.0");

  await page.getByRole("button", { name: "工具与能力" }).click();
  await expect(page.getByRole("heading", { name: "工具与能力管理" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Tool Registry" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Capability 映射" })).toBeVisible();
  await expect(page.getByText("当前 API Handler 已注册").first()).toBeVisible();
  const toolCard = page.locator(".capability-card").filter({ hasText: "builtin." }).first();
  await expect(toolCard).toBeVisible();
  await toolCard.getByRole("button", { name: "查看版本历史" }).click();
  const versionHistory = toolCard.locator(".tool-version-history");
  await expect(versionHistory).toBeVisible();
  await expect(versionHistory).toContainText("v");
  const toolToggle = toolCard.getByRole("button", { name: "禁用 Tool" });
  if (await toolToggle.count()) {
    await toolToggle.click();
    await expect(toolCard.getByText("已禁用")).toBeVisible();
    await toolCard.getByRole("button", { name: "启用 Tool" }).click();
    await expect(toolCard.getByText("已启用")).toBeVisible();
  }

  // Exercise the persisted Tool Version lifecycle through the real Go API.
  const stopVersion = toolCard.getByRole("button", { name: "停用版本" });
  await expect(stopVersion).toBeVisible();
  await stopVersion.click();
  await expect(toolCard.getByText("DISABLED", { exact: true })).toBeVisible();
  await toolCard.getByRole("button", { name: "激活版本" }).click();
  await expect(toolCard.getByText("ACTIVE", { exact: true })).toBeVisible();

  // The deployment API is backed by PostgreSQL and an isolated Executor admin
  // socket. CI intentionally has no Docker Executor, so this proves that an
  // offline Executor is persisted as FAILED rather than falsely shown installed.
  const deploymentList = await page.evaluate(async () => {
    const response = await fetch("/api/v1/admin/tool-deployments", { credentials: "same-origin" });
    return { status: response.status, payload: await response.json() };
  });
  expect(deploymentList.status).toBe(200);
  const deploymentCsrfBypass = await page.evaluate(async () => {
    const response = await fetch("/api/v1/admin/tools/00000000-0000-4000-8000-000000000001/versions/00000000-0000-4000-8000-000000000002/install", {
      method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json" }, body: "{}"
    });
    return response.status;
  });
  expect(deploymentCsrfBypass).toBe(403);
  const kaliCard = page.locator(".capability-card").filter({ hasText: "builtin.kali.nmap_tcp_fingerprint" }).first();
  await expect(kaliCard).toBeVisible();
  await kaliCard.getByRole("button", { name: "安装并健康检查" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "Executor 部署" })).toBeVisible();
  await expect(kaliCard.getByText("FAILED", { exact: true })).toBeVisible();
  await kaliCard.getByRole("button", { name: "查看部署操作历史" }).click();
  await expect(kaliCard.locator(".tool-version-history")).toContainText("INSTALL_FAILED");
  const healthcheckBeforeInstallationStatus = await page.evaluate(async () => {
    const inventoryResponse = await fetch("/api/v1/admin/tools", { credentials: "same-origin" });
    const inventory = await inventoryResponse.json() as { data?: { items?: Array<{ id:string; version_id:string; tool_key:string }> } };
    const kali = inventory.data?.items?.find(item => item.tool_key === "builtin.kali.nmap_tcp_fingerprint");
    if (!kali) return 0;
    const csrf = document.cookie.split("; ").find(value => value.startsWith("gq_csrf="))?.slice("gq_csrf=".length) ?? "";
    const response = await fetch("/api/v1/admin/tools/"+encodeURIComponent(kali.id)+"/versions/"+encodeURIComponent(kali.version_id)+"/health", {
      method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-CSRF-Token": decodeURIComponent(csrf) }, body: "{}"
    });
    return response.status;
  });
  expect(healthcheckBeforeInstallationStatus).toBe(409);
  const sharedRuntimeUninstallStatus = await page.evaluate(async () => {
    const inventoryResponse = await fetch("/api/v1/admin/tools", { credentials: "same-origin" });
    const inventory = await inventoryResponse.json() as { data?: { items?: Array<{ id:string; version_id:string; tool_key:string }> } };
    const kali = inventory.data?.items?.find(item => item.tool_key === "builtin.kali.nmap_tcp_fingerprint");
    if (!kali) return 0;
    const csrf = document.cookie.split("; ").find(value => value.startsWith("gq_csrf="))?.slice("gq_csrf=".length) ?? "";
    const response = await fetch("/api/v1/admin/tools/"+encodeURIComponent(kali.id)+"/versions/"+encodeURIComponent(kali.version_id)+"/uninstall", {
      method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-CSRF-Token": decodeURIComponent(csrf) }, body: "{}"
    });
    return response.status;
  });
  expect(sharedRuntimeUninstallStatus).toBe(409);
  const upgradeWithoutPriorVersionStatus = await page.evaluate(async () => {
    const inventoryResponse = await fetch("/api/v1/admin/tools", { credentials: "same-origin" });
    const inventory = await inventoryResponse.json() as { data?: { items?: Array<{ id:string; version_id:string; tool_key:string }> } };
    const kali = inventory.data?.items?.find(item => item.tool_key === "builtin.kali.nmap_tcp_fingerprint");
    if (!kali) return 0;
    const csrf = document.cookie.split("; ").find(value => value.startsWith("gq_csrf="))?.slice("gq_csrf=".length) ?? "";
    const response = await fetch("/api/v1/admin/tools/"+encodeURIComponent(kali.id)+"/versions/"+encodeURIComponent(kali.version_id)+"/upgrade", {
      method: "POST", credentials: "same-origin", headers: { "Content-Type": "application/json", "X-CSRF-Token": decodeURIComponent(csrf) }, body: "{}"
    });
    return response.status;
  });
  expect(upgradeWithoutPriorVersionStatus).toBe(409);

  await page.getByRole("button", { name: "系统管理" }).click();
  await expect(page.getByRole("heading", { name: "Worker 实例与生命周期" })).toBeVisible();
  const workerCards = page.locator(".worker-fleet-panel .worker-instance-card");
  await expect(workerCards).toHaveCount(4, { timeout: 15_000 });
  await expect(page.locator(".worker-fleet-panel .worker-state-healthy")).toHaveCount(4, { timeout: 15_000 });

  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
});


test("real PostgreSQL API enforces explicit project Skill binding from the browser", async ({ page }) => {
  test.setTimeout(60_000);
  await page.goto("/");
  await expect(page.getByRole("heading", { name: "登录鬼車" })).toBeVisible();
  await page.getByLabel("用户名").fill("e2e-admin");
  await page.getByLabel("密码").fill("e2e-password-strong-2026");
  await page.getByLabel("图形验证码").fill("E2E2E");
  await page.getByRole("button", { name: /登录/ }).click();
  await expect(page.getByRole("heading", { name: "AI 安全指挥中心" })).toBeVisible();

  await page.getByRole("button", { name: "技能管理" }).click();
  await expect(page.getByRole("heading", { name: "Skill 管理" })).toBeVisible();
  const projectSelect = page.getByLabel("目标项目");
  await expect(projectSelect).toContainText("Guiche Project Skill E2E", { timeout: 30_000 });
  await page.getByRole("button", { name: "读取项目绑定" }).click();

  const skillRow = page.locator(".skill-version-row").filter({ hasText: "e2e-project-scoped-review" });
  await expect(skillRow).toBeVisible();
  await expect(skillRow.getByRole("button", { name: "绑定到项目" })).toBeEnabled();
  await skillRow.getByRole("button", { name: "绑定到项目" }).click();
  await expect(skillRow.getByRole("button", { name: "解除项目绑定" })).toBeVisible();
  await expect(page.getByRole("status")).toContainText("Skill 已绑定到当前项目");

  await skillRow.getByRole("button", { name: "解除项目绑定" }).click();
  await expect(skillRow.getByRole("button", { name: "绑定到项目" })).toBeVisible();
  await expect(page.getByRole("status")).toContainText("Skill 已从当前项目解除绑定");

  // Verify the actual PostgreSQL-backed Memory review lifecycle in the same
  // synthetic Project, including CSRF rejection and both terminal decisions.
  const workspaceProjects = await page.evaluate(async () => {
    const workspaceResponse = await fetch("/api/v1/workspaces", { credentials: "same-origin" });
    const workspacePayload = await workspaceResponse.json() as { data?: { items?: Array<{ id: string }> } };
    const results: Array<{ id: string; name: string }> = [];
    for (const workspace of workspacePayload.data?.items ?? []) {
      const response = await fetch("/api/v1/projects?workspace_id=" + encodeURIComponent(workspace.id), { credentials: "same-origin" });
      const payload = await response.json() as { data?: { items?: Array<{ id: string; name: string }> } };
      results.push(...(payload.data?.items ?? []));
    }
    return results;
  });
  const memoryProject = workspaceProjects.find(item => item.name === "Guiche Project Skill E2E");
  expect(memoryProject).toBeDefined();
  const memoryListResponse = await page.evaluate(async (projectID) => {
    const response = await fetch("/api/v1/projects/" + encodeURIComponent(projectID) + "/memory", { credentials: "same-origin" });
    return { status: response.status, payload: await response.json() };
  }, memoryProject!.id);
  expect(memoryListResponse.status).toBe(200);
  expect(memoryListResponse.payload.data.pending_candidates.length).toBeGreaterThanOrEqual(2);
  expect(memoryListResponse.payload.data.pending_candidates.every((item: { memory: { project_id: string; scope_type: string } }) =>
    item.memory.project_id === memoryProject!.id && item.memory.scope_type === "PROJECT")).toBe(true);

  const memoryReviewCSRFBypass = await page.evaluate(async ({ projectID, candidateID }) => {
    const response = await fetch("/api/v1/projects/" + encodeURIComponent(projectID) +
      "/memory/candidates/" + encodeURIComponent(candidateID) + "/review", {
      method: "POST", credentials: "same-origin",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ decision: "APPROVED", reason: "The request must be rejected without CSRF." })
    });
    return response.status;
  }, {
    projectID: memoryProject!.id,
    candidateID: memoryListResponse.payload.data.pending_candidates[0].id
  });
  expect(memoryReviewCSRFBypass).toBe(403);

  await page.getByRole("button", { name: "记忆管理" }).click();
  await expect(page.getByRole("heading", { name: "分层记忆管理" })).toBeVisible();
  const memoryProjectSelect = page.getByLabel("当前项目");
  await expect(memoryProjectSelect).toContainText("Guiche Project Skill E2E");
  await memoryProjectSelect.selectOption(memoryProject!.id);

  const approvalCard = page.locator(".memory-candidate-list .capability-card").filter({ hasText: "E2E seeded project memory - approve" });
  await expect(approvalCard).toBeVisible();
  await expect(approvalCard).toContainText("T4 · 低可信");
  await approvalCard.getByLabel("审核备注（可选）").fill("Approved as contextual memory only; not a security finding or Evidence.");
  await approvalCard.getByRole("button", { name: "批准并启用" }).click();
  await expect(page.getByRole("status")).toContainText("候选记忆已批准");
  const approvedMemoryCard = page.locator(".memory-record-list .capability-card").filter({ hasText: "E2E seeded project memory - approve" }).last();
  await expect(approvedMemoryCard).toContainText("已启用");
  await approvedMemoryCard.getByRole("button", { name: "查看版本历史" }).click();
  await expect(approvedMemoryCard.locator(".skill-version-list")).toContainText("v1");
  await expect(approvedMemoryCard.locator(".skill-version-list")).toContainText("v2");
  await approvedMemoryCard.getByLabel("有效期（留空表示长期有效）").fill("2027-01-01T10:00");
  await approvedMemoryCard.getByLabel("有效期调整原因").fill("Set a reviewed retention boundary for this contextual memory.");
  await approvedMemoryCard.getByRole("button", { name: "保存有效期" }).click();
  await expect(page.getByRole("status")).toContainText("记忆有效期已更新");
  let expirationState = await page.evaluate(async (projectID) => {
    const response = await fetch("/api/v1/projects/" + encodeURIComponent(projectID) + "/memory", { credentials: "same-origin" });
    const payload = await response.json() as { data?: { items?: Array<{ title: string; valid_until?: string | null }> } };
    return payload.data?.items?.find(item => item.title === "E2E seeded project memory - approve")?.valid_until ?? null;
  }, memoryProject!.id);
  expect(expirationState).toBeTruthy();
  await approvedMemoryCard.getByLabel("有效期（留空表示长期有效）").fill("");
  await approvedMemoryCard.getByLabel("有效期调整原因").fill("Clear the retention boundary after review.");
  await approvedMemoryCard.getByRole("button", { name: "保存有效期" }).click();
  await expect(page.getByRole("status")).toContainText("记忆有效期已清除");
  expirationState = await page.evaluate(async (projectID) => {
    const response = await fetch("/api/v1/projects/" + encodeURIComponent(projectID) + "/memory", { credentials: "same-origin" });
    const payload = await response.json() as { data?: { items?: Array<{ title: string; valid_until?: string | null }> } };
    return payload.data?.items?.find(item => item.title === "E2E seeded project memory - approve")?.valid_until ?? null;
  }, memoryProject!.id);
  expect(expirationState).toBeNull();
  await approvedMemoryCard.getByLabel("记忆状态变更原因").fill("Archive after human review; retain the immutable decision history.");
  await approvedMemoryCard.getByRole("button", { name: "归档" }).click();
  await expect(page.getByRole("status")).toContainText("记忆已归档");
  await expect(approvedMemoryCard).toContainText("已归档");
  await expect(approvedMemoryCard.locator(".skill-version-list")).toContainText("v3");

  const rejectionCard = page.locator(".capability-card").filter({ hasText: "E2E seeded project memory - reject" });
  await expect(rejectionCard).toBeVisible();
  await rejectionCard.getByLabel("审核备注（可选）").fill("Rejected as stale and not suitable for future context.");
  await rejectionCard.getByRole("button", { name: "拒绝候选" }).click();
  await expect(page.getByRole("status")).toContainText("候选记忆已拒绝");
  await expect(page.locator(".capability-card").filter({ hasText: "E2E seeded project memory - reject" }).last()).toContainText("已失效");

  const reviewedMemory = await page.evaluate(async (projectID) => {
    const response = await fetch("/api/v1/projects/" + encodeURIComponent(projectID) + "/memory", { credentials: "same-origin" });
    const payload = await response.json() as { data?: { items?: Array<{ title: string; status: string }> } };
    return payload.data?.items ?? [];
  }, memoryProject!.id);
  expect(reviewedMemory.find(item => item.title === "E2E seeded project memory - approve")?.status).toBe("ARCHIVED");
  expect(reviewedMemory.find(item => item.title === "E2E seeded project memory - reject")?.status).toBe("INVALIDATED");
  await expect(page.getByText("当前项目没有待审核记忆")).toBeVisible();
});
