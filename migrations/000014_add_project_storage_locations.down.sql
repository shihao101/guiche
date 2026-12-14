DROP TRIGGER IF EXISTS trg_project_storage_root_immutable ON project_storage_locations;
DROP FUNCTION IF EXISTS prevent_project_storage_root_change();
DROP TABLE IF EXISTS project_storage_locations;
