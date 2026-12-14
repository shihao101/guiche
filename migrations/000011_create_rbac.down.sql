-- Development and isolated test databases only.
DROP TRIGGER IF EXISTS trg_builtin_role_delete ON roles;
DROP FUNCTION IF EXISTS prevent_builtin_role_delete();
DROP TRIGGER IF EXISTS trg_builtin_role_identity ON roles;
DROP FUNCTION IF EXISTS protect_builtin_role_identity();
DROP TRIGGER IF EXISTS trg_project_members_scope ON project_members;
DROP TRIGGER IF EXISTS trg_workspace_members_scope ON workspace_members;
DROP TRIGGER IF EXISTS trg_user_roles_scope ON user_roles;
DROP FUNCTION IF EXISTS enforce_role_scope_assignment();
DROP TABLE IF EXISTS project_members;
DROP TABLE IF EXISTS workspace_members;
DROP TABLE IF EXISTS user_roles;
DROP TABLE IF EXISTS role_permissions;
DROP TABLE IF EXISTS permissions;
DROP TABLE IF EXISTS roles;
