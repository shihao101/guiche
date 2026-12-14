# Linux systemd deployment

The Orchestrator/Agent Worker and the Docker/Kali executor are separate processes.

## Install

1. Build `guiche-worker`, `guiche-executor` and the other release binaries with the same release version.
2. Install binaries under `/opt/guiche/bin/`.
3. Create a dedicated `guiche` service account. Add it to the `docker` group only for the executor service.
4. Configure `/etc/guiche/guiche.env` with the PostgreSQL, model encryption and Kali settings. Do not place Docker credentials or model API keys in the executor socket request.
5. Install `deploy/systemd/guiche-executor.service` and `deploy/systemd/guiche-worker.service`.
6. When Kali execution is enabled, install the `deploy/systemd/guiche-worker.service.d/executor.conf` drop-in so the Worker requires the executor and uses its Unix socket.
7. Enable and start `guiche-executor.service` before `guiche-worker.service`.

## Docker Socket boundary

- Only `guiche-executor` may access `/var/run/docker.sock`; the executor is the only service added to the Docker supplementary group.
- `guiche-worker` does not parse `GQ_DOCKER_SOCKET` and does not construct a Docker Engine client.
- The Worker calls the isolated executor over `GQ_EXECUTOR_SOCKET=/run/guiche-executor/execute.sock`.
- The executor exposes only `POST /v1/execute` and `GET /health/ready` over a Unix-domain socket with mode `0600`; it does not expose a TCP listener or the Docker Engine API.
- The executor accepts a typed identity/target request and internally constructs one source-controlled TCP Top-100 Nmap command. There is no command, executable, flag, script or arbitrary argument field in the protocol.
- The Docker Engine socket remains a high-privilege host control surface. Keep the executor account and binary dedicated, protect its environment file, and do not mount the Docker Socket into API or Agent Worker containers.

The Kali executor remains optional. Without the Worker drop-in and `GQ_EXECUTOR_SOCKET`, the Kali handler is not registered and the Tool Gateway will not invoke it.

## Required environment

Executor:
- `GQ_KALI_IMAGE`: immutable digest-pinned Kali image reference.
- `GQ_DOCKER_SOCKET`: Docker Engine Unix socket path (default `/var/run/docker.sock`).
- `GQ_EXECUTOR_LISTEN_SOCKET`: executor IPC socket path (default `/run/guiche-executor/execute.sock`).
- `GQ_KALI_NETWORK`, `GQ_KALI_WORK_ROOT`, `GQ_KALI_MEMORY_BYTES`, `GQ_KALI_NANO_CPUS`, `GQ_KALI_PIDS_LIMIT`, `GQ_KALI_OUTPUT_LIMIT_BYTES`, `GQ_KALI_EXECUTION_TIMEOUT`: bounded container and execution configuration.
- `GQ_HTTP_PROXY`, `GQ_HTTPS_PROXY`, `GQ_ALL_PROXY`, `GQ_NO_PROXY`: optional container proxy configuration.

Worker:
- `GQ_EXECUTOR_SOCKET`: set by the systemd drop-in when the isolated executor is enabled.

All active testing remains bound by the persisted authorization Scope, the Policy Engine and Tool Gateway. Docker isolation is not a substitute for target authorization.
