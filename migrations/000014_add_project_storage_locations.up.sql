CREATE TABLE project_storage_locations (
    project_id UUID PRIMARY KEY
        REFERENCES projects(id) ON DELETE CASCADE,
    root_path TEXT NOT NULL UNIQUE,
    root_device BIGINT NOT NULL,
    root_inode BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (left(root_path, 1) = '/'),
    CHECK (length(root_path) BETWEEN 2 AND 4096),
    CHECK (root_device >= 0),
    CHECK (root_inode > 0)
);

CREATE FUNCTION prevent_project_storage_root_change()
RETURNS TRIGGER
LANGUAGE plpgsql
AS $$
BEGIN
    IF NEW.root_path IS DISTINCT FROM OLD.root_path
        OR NEW.root_device IS DISTINCT FROM OLD.root_device
        OR NEW.root_inode IS DISTINCT FROM OLD.root_inode THEN
        RAISE EXCEPTION 'project storage root is immutable'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER trg_project_storage_root_immutable
BEFORE UPDATE ON project_storage_locations
FOR EACH ROW
EXECUTE FUNCTION prevent_project_storage_root_change();
