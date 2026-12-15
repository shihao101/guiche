# Deployment files and compatibility notes

## Canonical mainline deployment

Use **`deploy/README.md` and `deploy/systemd/`** for the mainline deployment. That layout runs the API, Worker and isolated Executor as separate systemd services. The API and Worker share the `guiche` application UID to preserve private project-storage access; the Executor uses a separate `guiche-executor` UID and is the only process receiving `SupplementaryGroups=docker`. Do not add either application account persistently to the host Docker group. The execution and Tool-admin UDS use separate runtime directories and process-specific groups: only Worker receives `guiche-executor-clients`, and only API receives `guiche-executor-admin`.

The canonical environment examples are:

- `deploy/systemd/api.env.example`
- `deploy/systemd/executor.env.example`
- `deploy/systemd/worker.env.example`

## PostgreSQL Executor reader

The SQL grant script at `deployments/postgres/guiche-executor-reader.sql` is used by the canonical deployment. It creates the SELECT-only database role required for the Executor's final Tool Run / Policy / authorization recheck. Review the table/column grants whenever `internal/dockerexec/authorization.go` or `internal/database/migrate` changes.

## Legacy alternative environment samples

The files under `deployments/systemd/` are retained as legacy examples for an earlier deployment model. **Do not combine that model with the canonical `deploy/systemd/` units.** For new installations, use the canonical `deploy/` files and the split execution/admin UDS group design.

No deployment example means a production environment has been installed or security-tested. Replace all image/database placeholders, protect secrets out of Git, and complete the controlled self-owned Docker/Kali E2E before enabling active testing.
