# Linux systemd deployment

The API, Orchestrator/Agent Worker and Docker/Kali Executor are separate processes. The Docker Engine socket is a privileged host control surface and is only exposed to the dedicated Executor service.

## Install

1. Build `guiche-api`, `guiche-worker`, `guiche-executor` and `guiche-migrate` from the same release commit.
2. Install binaries under `/opt/guiche/bin/`.
3. Create the shared application account `guiche` for the API and Worker, plus a separate `guiche-executor` account. Create groups `guiche-executor-clients` (Worker access to execution-only IPC) and `guiche-executor-admin` (API access to Tool lifecycle IPC). Add the Worker service's process only to the former and the API service's process only to the latter using their unit-level `SupplementaryGroups`; do not add either group to the shared account globally. **Do not add any application account to the persistent Docker group.** systemd adds the Docker group only to the separate Executor process using its unit-level `SupplementaryGroups=docker`.
4. Create `/var/lib/guiche/projects` and other API/Worker project roots owned by `guiche:guiche`, mode `0700`; create the Executor work root owned by `guiche-executor:guiche-executor`, mode `0700`.
5. Copy `executor.env.example` to `/etc/guiche/executor.env` and `worker.env.example` to `/etc/guiche/worker.env`. Set real credentials through a secret manager or protected environment files; never commit them.
6. Create the SELECT-only Executor database login using `deployments/postgres/guiche-executor-reader.sql`. Use that credential only in `executor.env`; the Worker uses the regular application database account.
7. Install `deploy/systemd/guiche-api.service`, `deploy/systemd/guiche-executor.service`, `deploy/systemd/guiche-worker.service` and the Worker drop-in `deploy/systemd/guiche-worker.service.d/executor.conf`. Configure the API service's protected `/etc/guiche/api.env` from `api.env.example`.
8. Run `systemctl daemon-reload`, enable and start the Executor, then enable and start the Worker. Run database migrations separately using `guiche-migrate` before starting application services.

## Docker Socket boundary

- Only the Executor service receives Docker group membership. The `guiche` OS account itself must not be persistently listed in the Docker group; otherwise the Worker would inherit Docker access too.
- The Worker does not construct a Docker Engine client and calls the Executor over `GQ_EXECUTOR_SOCKET=/run/guiche-executor/execute.sock`.
- The execution UDS is restricted to the Worker client group; the Tool admin UDS is restricted to the API admin group. They use separate runtime directories and process-specific supplementary GIDs. Although API and Worker share the `guiche` UID for private project storage, the admin socket is owned by the distinct `guiche-executor` UID and its directory grants access only to the API admin group, so the Worker cannot access it. The API cannot access the Docker Engine socket. No TCP listener is exposed.
- The IPC protocol is typed and narrow. It accepts only the registered fixed `builtin.kali.nmap_tcp_fingerprint` profile and does not accept a command, executable, shell fragment, Nmap flags or arbitrary arguments.
- Immediately before Docker execution, the Executor rechecks the persisted Tool Run, the matching `AUTO_ALLOWED / CONTROLLED_ACTIVE / R1` Policy Decision, Task/Agent Run and live lease, active user-confirmed authorization, exact INCLUDE target and EXCLUDE precedence. The resolved IPv4 must also be explicitly included and not excluded.
- Keep Docker Socket access, Executor binary, executor environment file and database reader credential restricted to administrators.

## Required environment

Executor (`/etc/guiche/executor.env`):

- `GQ_KALI_IMAGE`: immutable Kali image digest, not a mutable tag.
- `GQ_DOCKER_SOCKET`: defaults to `/var/run/docker.sock`.
- `GQ_EXECUTOR_DATABASE_URL`: SELECT-only database role for the last-boundary authorization query.
- `GQ_EXECUTOR_LISTEN_SOCKET`: defaults to `/run/guiche-executor/execute.sock`.
- `GQ_EXECUTOR_SOCKET_GID`: numeric GID of `guiche-executor-clients`.
- `GQ_EXECUTOR_ADMIN_LISTEN_SOCKET`: defaults to `/run/guiche-executor-admin/admin.sock`.
- `GQ_EXECUTOR_ADMIN_SOCKET_GID`: numeric GID of `guiche-executor-admin`.
- `GQ_KALI_WORK_ROOT`: defaults in the unit to `/var/lib/guiche/execution`.
- `GQ_KALI_NETWORK`, `GQ_KALI_MEMORY_BYTES`, `GQ_KALI_NANO_CPUS`, `GQ_KALI_PIDS_LIMIT`, `GQ_KALI_OUTPUT_LIMIT_BYTES`, `GQ_KALI_EXECUTION_TIMEOUT`: bounded container configuration.
- `GQ_HTTP_PROXY`, `GQ_HTTPS_PROXY`, `GQ_ALL_PROXY`, `GQ_NO_PROXY`: optional outbound proxy configuration.

API (`/etc/guiche/api.env`):

- `GQ_DATABASE_URL`, `GQ_AUTH_HMAC_KEY`, `GQ_MODEL_ENCRYPTION_KEY_HEX`, `GQ_PROJECT_STORAGE_ROOTS`: application configuration and secrets.
- `GQ_EXECUTOR_ADMIN_SOCKET`: `/run/guiche-executor-admin/admin.sock`; only the API service belongs to its group.

Worker (`/etc/guiche/worker.env`):

- `GQ_DATABASE_URL`: application database connection.
- `GQ_MODEL_ENCRYPTION_KEY_HEX`: exactly 32 bytes encoded as 64 hexadecimal characters.
- `GQ_PROJECT_STORAGE_ROOTS`: absolute writable project storage roots.
- `GQ_EXECUTOR_SOCKET`: supplied by the systemd drop-in when Kali execution is enabled.

## Validation before use

Verify `id guiche` does not show membership in `docker`; verify the Executor process has Docker access while the Worker process does not; verify separate execution/admin UDS owner, group and mode; verify Worker is not a member of `guiche-executor-admin` and API is not a member of `docker`; confirm the Executor DB login cannot write or read model credentials; then run the self-owned lab E2E using a digest-pinned Kali image. Record Docker daemon version, image digest, authorization fixture, Tool Run, Policy Decision, Evidence hash and container cleanup outcome.

A passing CI run does not prove that a target Linux installation, Docker Daemon or Kali container has passed operational E2E. Docker isolation is not a substitute for target authorization.
