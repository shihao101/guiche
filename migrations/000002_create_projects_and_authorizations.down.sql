-- Development and isolated test databases only.
DROP TRIGGER IF EXISTS trg_projects_storage_key_immutable ON projects;
DROP FUNCTION IF EXISTS prevent_project_storage_key_change();
DROP TABLE IF EXISTS test_identities;
DROP TABLE IF EXISTS engagements;
DROP TABLE IF EXISTS authorization_scopes;
DROP TABLE IF EXISTS authorizations;
DROP TABLE IF EXISTS projects;
