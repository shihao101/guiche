# Deployment files and compatibility notes

## Canonical mainline deployment

Use **`deploy/README.md` and `deploy/systemd/`** for the mainline deployment. That layout runs the API, Worker and isolated Executor as separate systemd services. The Worker and Executor use the dedicated `guiche` service UID; only the Executor systemd unit receives `SupplementaryGroups=docker`. Do not add the account persistently to the host Docker group. The Executor UDS defaults to owner-only mode `0600`; the Worker can connect as the same UID.

The canonical environment examples are:

- `deploy/systemd/executor.env.example`
- `deploy/systemd/worker.env.example`

## PostgreSQL Executor reader

The SQL grant script at `deployments/postgres/guiche-executor-reader.sql` is used by the canonical deployment. It creates the SELECT-only database role required for the Executor's final Tool Run / Policy / authorization recheck. Review the table/column grants whenever `internal/dockerexec/authorization.go` or `internal/database/migrate` changes.

## Legacy alternative environment samples

The files under `deployments/systemd/` are retained as legacy examples for an earlier deployment model using separate OS users and a dedicated client group with a `0660` socket. **Do not combine that model with the canonical `deploy/systemd/` units.** For new installations, use the canonical `deploy/` files and the `0600` same-UID socket design.

No deployment example means a production environment has been installed or security-tested. Replace all image/database placeholders, protect secrets out of Git, and complete the controlled self-owned Docker/Kali E2E before enabling active testing.
