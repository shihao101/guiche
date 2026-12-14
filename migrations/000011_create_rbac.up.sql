CREATE TABLE roles (
    id UUID PRIMARY KEY,
    role_key TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    scope TEXT NOT NULL
        CHECK (scope IN ('PLATFORM', 'WORKSPACE', 'PROJECT')),
    description TEXT NOT NULL DEFAULT '',
    is_builtin BOOLEAN NOT NULL DEFAULT FALSE,
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'DISABLED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (id, scope)
);

CREATE TABLE permissions (
    id UUID PRIMARY KEY,
    permission_key TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE role_permissions (
    role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id UUID NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (role_id, permission_id)
);

CREATE INDEX idx_role_permissions_permission
    ON role_permissions(permission_id, role_id);

CREATE TABLE user_roles (
    id UUID PRIMARY KEY,
    user_id UUID NOT NULL REFERENCES user_accounts(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES roles(id),
    assigned_by UUID REFERENCES user_accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, role_id)
);

CREATE INDEX idx_user_roles_role
    ON user_roles(role_id, user_id);

CREATE TABLE workspace_members (
    id UUID PRIMARY KEY,
    workspace_id UUID NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES user_accounts(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES roles(id),
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'SUSPENDED', 'REMOVED')),
    added_by UUID REFERENCES user_accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (workspace_id, user_id),
    UNIQUE (id, workspace_id, user_id)
);

CREATE INDEX idx_workspace_members_user
    ON workspace_members(user_id, status);

CREATE TABLE project_members (
    id UUID PRIMARY KEY,
    project_id UUID NOT NULL,
    workspace_id UUID NOT NULL,
    user_id UUID NOT NULL,
    workspace_member_id UUID NOT NULL,
    role_id UUID NOT NULL REFERENCES roles(id),
    status TEXT NOT NULL DEFAULT 'ACTIVE'
        CHECK (status IN ('ACTIVE', 'SUSPENDED', 'REMOVED')),
    added_by UUID REFERENCES user_accounts(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (project_id, workspace_id)
        REFERENCES projects(id, workspace_id) ON DELETE CASCADE,
    FOREIGN KEY (workspace_member_id, workspace_id, user_id)
        REFERENCES workspace_members(id, workspace_id, user_id) ON DELETE CASCADE,
    UNIQUE (project_id, user_id),
    UNIQUE (id, project_id, user_id)
);

CREATE INDEX idx_project_members_user
    ON project_members(user_id, status);

CREATE INDEX idx_project_members_project_role
    ON project_members(project_id, role_id, status);

CREATE FUNCTION enforce_role_scope_assignment()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
DECLARE
    actual_scope TEXT;
    role_status TEXT;
    expected_scope TEXT := TG_ARGV[0];
BEGIN
    SELECT scope, status
      INTO actual_scope, role_status
      FROM roles
     WHERE id = NEW.role_id
     FOR KEY SHARE;

    IF NOT FOUND OR role_status <> 'ACTIVE' OR actual_scope <> expected_scope THEN
        RAISE EXCEPTION 'role is inactive or has an invalid scope for this assignment'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_user_roles_scope
BEFORE INSERT OR UPDATE OF role_id ON user_roles
FOR EACH ROW EXECUTE FUNCTION enforce_role_scope_assignment('PLATFORM');

CREATE TRIGGER trg_workspace_members_scope
BEFORE INSERT OR UPDATE OF role_id ON workspace_members
FOR EACH ROW EXECUTE FUNCTION enforce_role_scope_assignment('WORKSPACE');

CREATE TRIGGER trg_project_members_scope
BEFORE INSERT OR UPDATE OF role_id ON project_members
FOR EACH ROW EXECUTE FUNCTION enforce_role_scope_assignment('PROJECT');

CREATE FUNCTION protect_builtin_role_identity()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.is_builtin AND (
        NEW.role_key IS DISTINCT FROM OLD.role_key
        OR NEW.scope IS DISTINCT FROM OLD.scope
        OR NEW.is_builtin IS DISTINCT FROM OLD.is_builtin
    ) THEN
        RAISE EXCEPTION 'built-in role identity is immutable'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_builtin_role_identity
BEFORE UPDATE ON roles
FOR EACH ROW EXECUTE FUNCTION protect_builtin_role_identity();

CREATE FUNCTION prevent_builtin_role_delete()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF OLD.is_builtin THEN
        RAISE EXCEPTION 'built-in roles cannot be deleted'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN OLD;
END;
$$;

CREATE TRIGGER trg_builtin_role_delete
BEFORE DELETE ON roles
FOR EACH ROW EXECUTE FUNCTION prevent_builtin_role_delete();


-- Seed stable permissions used by built-in roles. Custom permissions remain additive.
INSERT INTO permissions(id, permission_key, description) VALUES
('91000000-0000-4000-8000-000000000001', 'platform.users.read', '查看平台用户'),
('91000000-0000-4000-8000-000000000002', 'platform.users.manage', '创建、禁用和管理平台用户'),
('91000000-0000-4000-8000-000000000003', 'platform.roles.read', '查看平台角色和权限'),
('91000000-0000-4000-8000-000000000004', 'platform.roles.manage', '管理平台角色和权限'),
('91000000-0000-4000-8000-000000000005', 'platform.config.read', '查看平台配置'),
('91000000-0000-4000-8000-000000000006', 'platform.config.manage', '修改平台配置'),
('91000000-0000-4000-8000-000000000007', 'platform.models.manage', '管理模型 Provider 和路由'),
('91000000-0000-4000-8000-000000000008', 'platform.skills.manage', '管理全局 Skill'),
('91000000-0000-4000-8000-000000000009', 'platform.knowledge.manage', '管理全局 Knowledge'),
('91000000-0000-4000-8000-000000000010', 'platform.tools.manage', '管理 Tool 与 Capability'),
('91000000-0000-4000-8000-000000000011', 'platform.audit.read', '查看系统审计记录'),
('91000000-0000-4000-8000-000000000012', 'workspace.read', '查看 Workspace'),
('91000000-0000-4000-8000-000000000013', 'workspace.manage', '管理 Workspace 成员与设置'),
('91000000-0000-4000-8000-000000000014', 'project.create', '在 Workspace 中创建 Project'),
('91000000-0000-4000-8000-000000000015', 'project.read', '查看 Project'),
('91000000-0000-4000-8000-000000000016', 'project.manage', '管理 Project 和成员'),
('91000000-0000-4000-8000-000000000017', 'project.delete', '删除 Project'),
('91000000-0000-4000-8000-000000000018', 'assessment.manage', '管理测试活动与授权'),
('91000000-0000-4000-8000-000000000026', 'assessment.read', '查看测试活动与任务'),
('91000000-0000-4000-8000-000000000019', 'assessment.execute', '发起授权范围内的安全评估'),
('91000000-0000-4000-8000-000000000020', 'asset.read', '查看资产'),
('91000000-0000-4000-8000-000000000021', 'finding.read', '查看漏洞发现'),
('91000000-0000-4000-8000-000000000022', 'evidence.read', '查看证据'),
('91000000-0000-4000-8000-000000000023', 'report.read', '查看报告'),
('91000000-0000-4000-8000-000000000024', 'report.generate', '生成报告'),
('91000000-0000-4000-8000-000000000025', 'approval.review', '审查和处理审批请求');

INSERT INTO roles(id, role_key, name, scope, description, is_builtin) VALUES
('92000000-0000-4000-8000-000000000001', 'PLATFORM_OWNER', '平台所有者', 'PLATFORM', '平台最高管理角色', TRUE),
('92000000-0000-4000-8000-000000000002', 'PLATFORM_ADMIN', '平台管理员', 'PLATFORM', '平台日常管理角色', TRUE),
('92000000-0000-4000-8000-000000000003', 'PLATFORM_OPERATOR', '平台操作员', 'PLATFORM', '平台运维操作角色', TRUE),
('92000000-0000-4000-8000-000000000004', 'PLATFORM_AUDITOR', '平台审计员', 'PLATFORM', '平台审计只读角色', TRUE),
('92000000-0000-4000-8000-000000000005', 'STANDARD_USER', '标准用户', 'PLATFORM', '普通平台用户角色', TRUE),
('92000000-0000-4000-8000-000000000006', 'WORKSPACE_OWNER', 'Workspace 所有者', 'WORKSPACE', 'Workspace 所有者角色', TRUE),
('92000000-0000-4000-8000-000000000007', 'WORKSPACE_ADMIN', 'Workspace 管理员', 'WORKSPACE', 'Workspace 管理角色', TRUE),
('92000000-0000-4000-8000-000000000008', 'WORKSPACE_MEMBER', 'Workspace 成员', 'WORKSPACE', 'Workspace 普通成员角色', TRUE),
('92000000-0000-4000-8000-000000000009', 'WORKSPACE_AUDITOR', 'Workspace 审计员', 'WORKSPACE', 'Workspace 只读审计角色', TRUE),
('92000000-0000-4000-8000-000000000010', 'PROJECT_OWNER', 'Project 所有者', 'PROJECT', 'Project 所有者角色', TRUE),
('92000000-0000-4000-8000-000000000011', 'PROJECT_MANAGER', 'Project 管理员', 'PROJECT', 'Project 管理角色', TRUE),
('92000000-0000-4000-8000-000000000012', 'SECURITY_TESTER', '安全测试人员', 'PROJECT', '执行授权范围内安全测试', TRUE),
('92000000-0000-4000-8000-000000000013', 'REPORT_VIEWER', '报告查看者', 'PROJECT', '查看报告与结果', TRUE),
('92000000-0000-4000-8000-000000000014', 'PROJECT_VIEWER', 'Project 查看者', 'PROJECT', 'Project 只读角色', TRUE);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000001', id FROM permissions;

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000002', id
FROM permissions
WHERE permission_key <> 'platform.roles.manage';

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000003', id
FROM permissions
WHERE permission_key IN (
    'platform.config.read',
    'platform.tools.manage',
    'platform.audit.read',
    'workspace.read'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000004', id
FROM permissions
WHERE permission_key IN (
    'platform.users.read',
    'platform.roles.read',
    'platform.config.read',
    'platform.audit.read',
    'workspace.read',
    'project.read',
    'asset.read',
    'finding.read',
    'evidence.read',
    'report.read'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000005', id
FROM permissions
WHERE permission_key IN ('workspace.read', 'project.read');

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000006', id
FROM permissions
WHERE permission_key IN (
    'workspace.read', 'workspace.manage', 'project.create',
    'project.read', 'project.manage', 'project.delete'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000007', id
FROM permissions
WHERE permission_key IN (
    'workspace.read', 'workspace.manage', 'project.create',
    'project.read', 'project.manage', 'project.delete'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000008', id
FROM permissions
WHERE permission_key IN ('workspace.read', 'project.create', 'project.read');

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000009', id
FROM permissions
WHERE permission_key IN ('workspace.read', 'project.read', 'asset.read', 'finding.read', 'evidence.read', 'report.read');

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000010', id
FROM permissions
WHERE permission_key IN (
    'project.read', 'project.manage', 'project.delete',
    'assessment.manage', 'assessment.execute', 'asset.read',
    'finding.read', 'evidence.read', 'report.read', 'report.generate',
    'approval.review'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000011', id
FROM permissions
WHERE permission_key IN (
    'project.read', 'project.manage',
    'assessment.manage', 'assessment.execute', 'asset.read',
    'finding.read', 'evidence.read', 'report.read', 'report.generate',
    'approval.review'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000012', id
FROM permissions
WHERE permission_key IN (
    'project.read', 'assessment.read', 'assessment.execute',
    'asset.read', 'finding.read', 'evidence.read', 'report.read'
);

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000013', id
FROM permissions
WHERE permission_key IN ('project.read', 'finding.read', 'evidence.read', 'report.read');

INSERT INTO role_permissions(role_id, permission_id)
SELECT '92000000-0000-4000-8000-000000000014', id
FROM permissions
WHERE permission_key IN ('project.read', 'asset.read', 'finding.read', 'evidence.read', 'report.read');
