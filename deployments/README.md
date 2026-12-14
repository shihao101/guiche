# Guiche deployment security baseline

## Process separation

Run the binaries as different operating-system identities:

- `guiche-api`: no Docker group membership and no Docker socket mount.
- `guiche-worker`: no Docker group membership; only membership in `guiche-executor-clients`.
- `guiche-executor`: the only Guiche process in the Docker group. It owns the Docker Engine connection and the digest-pinned Kali container lifecycle.

Create the service users and groups through the host configuration-management system. The Executor's primary group should be `guiche-executor-clients`; add `guiche-executor` to the Docker group as a supplementary group. Add `guiche-worker` to `guiche-executor-clients`, but never to the Docker group.

The Executor creates `/run/guiche-executor/execute.sock` with mode `0660` and its dedicated client group when `GQ_EXECUTOR_SOCKET_GID` is configured. The parent directory is mode `0710`; clients can traverse to the known socket path but cannot list the directory. Without a configured GID, the socket is private to the Executor UID (mode `0600`).

The local protocol is deliberately narrow. It accepts only the fixed `builtin.kali.nmap_tcp_fingerprint` profile. It rejects arbitrary executable names, shell fragments and caller-supplied flags. Before Docker is called, the Executor performs a database-side recheck of the persisted Tool Run, the matching AUTO_ALLOWED R1 Policy Decision, Task/Agent Run binding, live lease, active authorization, exact INCLUDE target and EXCLUDE precedence. Configure `GQ_EXECUTOR_DATABASE_URL` with the SELECT-only role in `postgres/guiche-executor-reader.sql`; do not reuse the migration or application-write credential.

## Install

1. Create the system users/groups and storage paths using host configuration management.
2. Create a least-privilege PostgreSQL read-only login for the Executor; set its password outside source control.
3. Copy `systemd/executor.env.example` to `/etc/guiche/executor.env` and replace all placeholders using a secret manager. The Kali image must use an immutable digest.
4. Copy `systemd/worker.env.example` to `/etc/guiche/worker.env`; provide the model encryption key from a secret manager.
5. Install the binaries as `/usr/local/bin/guiche-executor` and `/usr/local/bin/guiche-worker`.
6. Install the service units from `systemd/`, run `systemctl daemon-reload`, enable the Executor, then start the Worker.
7. Verify `/run/guiche-executor/execute.sock` ownership/mode, and confirm with `id guiche-worker` that the Worker is not in the Docker group.

## Important

- The example Kali registry and digest are placeholders and must be replaced; no image is pulled by mutable tag.
- This baseline does not claim a successful production deployment. Run the controlled self-owned lab E2E and record image digest, Docker daemon version, authorization fixture, Tool Run, Policy Decision, Evidence hash and container cleanup result.
- Container network access is not authorization. The Executor's last-boundary database check is mandatory, and no tool profile may expand target scope.
