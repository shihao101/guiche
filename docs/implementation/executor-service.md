# Guiche V1.0 独立 Kali Executor 部署与验收

## 目的和进程边界

Kali Docker 的宿主机 Docker Socket 只允许专用 Go Docker Manager 进程访问。API、Orchestrator/Agent Worker、Python Executor、Agent 和 Kali 容器都不直接持有 Docker Socket。

当前实现由两个进程组成：

- `guiche-worker`：只通过本机 Unix Domain Socket 调用固定执行协议，不创建 Docker Engine 连接。
- `guiche-executor`：独立运行 Go Docker Manager，直接访问 Docker Socket；只提供 `POST /v1/execute`，不提供通用 Shell、命令、镜像或 Docker API 代理。

Unix Socket 默认路径为 `/run/guiche/guiche-executor.sock`，权限为 `0660`。服务目录由 systemd 创建为 `guiche:guiche` 的 `0750` 目录。Worker 需以相同的 `guiche` 组运行才能访问。Endpoint 仅绑定 Unix Socket，不监听 TCP 端口。

## 配置

在 `/etc/guiche/guiche.env` 设置由部署者管理的值：

```dotenv
GQ_KALI_IMAGE=registry.example.invalid/security/kali-guiche@sha256:<64位镜像摘要>
GQ_HTTP_PROXY=
GQ_HTTPS_PROXY=
GQ_ALL_PROXY=
GQ_NO_PROXY=
GQ_EXECUTOR_SOCKET=/run/guiche/guiche-executor.sock
GQ_DOCKER_SOCKET=/var/run/docker.sock
GQ_KALI_NETWORK=guiche-egress
GQ_KALI_WORK_ROOT=/var/lib/guiche/execution
GQ_KALI_MEMORY_BYTES=1073741824
GQ_KALI_NANO_CPUS=1000000000
GQ_KALI_PIDS_LIMIT=256
GQ_KALI_OUTPUT_LIMIT_BYTES=262144
GQ_KALI_EXECUTION_TIMEOUT=90s
GQ_KALI_STOP_TIMEOUT_SECONDS=5
```

将示例镜像地址替换为部署者自行构建、扫描并推送的 Kali 镜像地址及其真实 Digest。镜像必须包含 `nmap`。本仓库不虚构或内置一个未经构建验证的镜像 Digest。

## 安装与启动

将 `deploy/systemd/guiche-executor.service` 安装到 `/etc/systemd/system/`，确保专用账户 `guiche` 存在，且目录 `/var/lib/guiche` 由该账户可写。该 service 使用 `SupplementaryGroups=docker` 访问 Rootful Docker Socket；Docker 组具备很强的宿主机权限，部署时必须限制该专用账户的登录能力，并优先单独评估 Rootless Docker。

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now guiche-executor.service
sudo systemctl status guiche-executor.service
```

Worker 的同一环境文件中设置 `GQ_EXECUTOR_SOCKET=/run/guiche/guiche-executor.sock` 后重启 `guiche-worker`，Tool Gateway 才会注册这项 Kali 能力。未配置该变量时，Kali 能力不注册；Executor 不可连接时，工具调用失败关闭，不会回退到 Worker 自行访问 Docker Socket。

## V1.0 当前执行能力边界

当前接入的 Kali 主动工具包含固定配置的 TCP 和 UDP 单主机服务指纹。两者仍是受控 Tool Profile，而不是任意 Shell 执行器：

- 一个任务调用最多允许一个已授权的 DOMAIN、SUBDOMAIN 或 IPv4 目标。
- TCP/UDP 由 AI 选择传输类型和端口表达式，使用固定 Nmap argv Profile；UDP 容器仅额外获得 NET_RAW，TCP 不增加 Linux capability。
- 不允许 Agent 传递任意 shell、可执行文件名、Nmap 脚本或第二个目标；命令由注册的 Tool + Capability Profile 构造。
- 暂不支持通用 Kali CLI Profile、动态 apt 安装、IPv6、CIDR/IP 段、漏洞利用脚本、口令攻击、DoS 或状态变更；这些能力不得被误报为已接通。
- 工具输出只作为不可变 Evidence 保存；不直接认定漏洞。Finding 仍须经 LLM 结合证据进行独立判断。
- Tool Gateway 仍先验证当前用户、活动项目、有效授权、任务目标、排除范围和执行预算。Unix Socket 并不替代 Policy Engine。

## 自建数据测试

CI 自建测试会使用 Fake Docker Engine 和 example.test 等文档保留测试域名，不会访问真实公网目标。覆盖内容包括：

1. 固定命令和 Top 100 TCP 参数。
2. URL、命令注入字符、CIDR、IPv6、非法工具名拒绝。
3. 容器创建、启动、输出读取和清理生命周期。
4. Unix Socket 请求/响应、0660 权限、关闭清理、拒绝替换普通文件。
5. Agent 伪造的 target/command 参数不会传给 Executor。
6. 多目标、未匹配授权目标、排除目标和 IP 段目标拒绝。

## 部署者本地验收

部署者应先在自有测试环境里启动一个无敏感数据的本地 TCP 测试服务，将单一测试主机/IPv4 明确加入授权范围，确认授权生效后由 Web UI 发起任务。检查 tool_runs、Policy Decision 和 Evidence 是否关联到同一任务，并确认服务停止后容器已清理。不要把未授权的第三方资产作为验证目标。
