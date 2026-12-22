# aisuan-server — AISUAN 交付服务端（内网基础版）

`aisuan-server` 是 AISUAN 交付工具链的服务端组件，用于在可信内网中汇集被测机的
心跳与证据包，并提供网页 SSH 终端、远程下发执行（如 `aisuan collect --json`）、
SFTP 文件管理与报告归档下载。**服务端不做任何自动判定**（不自动判合格），所有
交付结论仍需人工复核确认；本轨道只负责数据与通道。

- 单二进制、CGO-free（SQLite 使用纯 Go 的 `modernc.org/sqlite`），无需 `libsqlite3`。
- 前端（原生 HTML/JS/CSS + vendored xterm.js）通过 `go:embed` 编入二进制，离线可用，无 CDN 依赖。
- 数据全部落在 `--data-dir`（默认 `/var/lib/aisuan-server`）：
  - `server.db`（SQLite，WAL 模式）：节点、SSH 凭据、执行历史、报告元数据；
  - `reports/`：被测机推送的 tar.gz 报告证据包归档文件（随机文件名保存）。

## 安全边界（务必阅读）

1. **无鉴权**：所有 HTTP API 与 Web 页面均未做身份认证，WebSocket 终端接口仅校验
   `Origin` 同源。只应部署在可信内网（隔离管理网/VPN），通过宿主机防火墙、安全组
   或反向代理限制来源 IP；**不要直接暴露到公网**。如需对外，请在反向代理层加
   HTTPS + 认证。
2. **SSH 主机指纹不校验**：第一版 `RealDialer` 显式使用 `ssh.InsecureIgnoreHostKey()`，
   不校验被测机主机密钥（存在中间人风险，内网基础版取舍）。后续可改为 TOFU/known_hosts。
3. **SSH 凭据明文存本地**：密码/私钥保存在 `--data-dir` 下的 SQLite 中（数据目录
   权限 `0700`，数据库与报告文件 `0600`），接口不会回显凭据内容。请确保数据目录
   所在磁盘与备份的访问控制，不要提交到版本库。Web 界面登记凭据后所有访问者均可
   使用该凭据连接对应节点。
4. **WebSocket 终端**：能访问服务端的人即可通过已登记凭据获得被测机 Shell，界面与
   审计能力有限；请在断网/受控环境中使用。
5. 服务端不主动扫描或发现节点，节点清单完全来自被测机主动上报的 beacon。

## 运行方式一：Docker Compose（推荐）

```bash
# 在仓库根目录执行
docker compose up -d --build

# 查看健康状态与日志
docker compose ps
docker compose logs -f aisuan-server

# 停止（保留数据卷）
docker compose down
# 连同数据卷一起清理（会删除凭据与报告！）
docker compose down -v
```

默认映射 `8080:8080`，数据持久化在命名卷 `aisuan-server-data`（容器内
`/var/lib/aisuan-server`）。浏览器访问 `http://<服务器IP>:8080/`。

镜像为多阶段构建：`golang:1.27-alpine` 中以 `CGO_ENABLED=0` 静态编译
`./cmd/aisuan-server`，运行阶段基于 `alpine:3.22`，以非 root 用户 `aisuan` 运行，
数据目录权限 `0700`。集群离线环境请提前在有网机器 `docker save` 后导入，或在
Dockerfile 中指定内网镜像源与 `GOPROXY`。

## 运行方式二：原生二进制

```bash
# 编译（交叉编译示例：CGO_ENABLED=0 GOOS=linux GOARCH=amd64）
go build -trimpath -ldflags="-s -w" -o aisuan-server ./cmd/aisuan-server

# 准备数据目录并运行（默认 --listen :8080，--data-dir /var/lib/aisuan-server）
sudo install -d -m 0700 /var/lib/aisuan-server
./aisuan-server --listen :8080 --data-dir /var/lib/aisuan-server

# 查看帮助
./aisuan-server --help
```

启动后会打印实际监听地址与数据目录（例如
`aisuan-server 启动：监听 [::]:8080，数据目录 /var/lib/aisuan-server`）。
进程收到 `SIGINT`/`SIGTERM` 时执行优雅退出（最多等待 10 秒完成在途请求）。

> 监听 `:8080` 绑定所有网卡；可用 `--listen 127.0.0.1:8080` 仅本机访问，
> 再通过 Nginx/Caddy 反代并加 HTTPS 与鉴权。

## 运行方式三：源码 `go run` 开发迭代

```bash
# 依赖拉取（GOPROXY=https://goproxy.cn,direct 时国内更快）
go mod download

# 启动开发实例：数据放临时目录，避免污染系统路径
go run ./cmd/aisuan-server --listen 127.0.0.1:8080 --data-dir ./data

# 跑测试（不需要真实 sshd；SSH/SFTP/SQLite/HTTP 均可用注入替身测试）
go vet ./...
go test ./...
```

仓库还提供 skip-if-unavailable 的本机端到端闭环测试（检测到 `sshd` 与 22 端口
可用时才运行，否则跳过并在测试输出中说明）：beacon → 节点列表 → exec → 文件上传/
下载 → 报告归档上传/下载。

## 网页界面

浏览器打开 `http://<服务器IP>:8080/`：

| 页面 | 路径 | 说明 |
| --- | --- | --- |
| 机器列表 | `/` | 节点列表、最近心跳时间、在线/离线状态（90 秒窗口内为在线），10 秒轮询刷新 |
| 节点详情 | `/node.html?id=<machine_id>` | 节点信息、SSH 凭据登记表单（密码优先/私钥可选）、下发执行（默认 `aisuan collect --json`、可设超时）、执行历史、最近报告摘要 |
| 网页终端 | `/terminal.html?node=<machine_id>` | xterm.js 终端，WebSocket PTY 转发，支持窗口缩放同步 |
| 文件管理 | `/files.html?node=<machine_id>` | 浏览远端家目录（相对路径）、上传/下载（SFTP） |
| 报告归档 | `/reports.html` | 上传/列表/下载 tar.gz 证据包，展示清单摘要与 `evidence-package.json` 内容 |

先让被测机运行 `aisuan agent`（或手工 `curl` 上报 beacon）使节点出现在列表，再在
节点详情页登记 SSH 凭据，之后才可使用终端、下发执行与文件管理（未登记会提示先登记）。

## API 一览

所有 API 返回 JSON（`Content-Type: application/json`），错误统一为 `{"error":"中文说明"}`。

| 方法与路径 | 说明 |
| --- | --- |
| `POST /api/v1/beacon` | 接收 `contract.NodeReport` 心跳（`machine_id` 必填），幂等 upsert，刷新 `last_seen`；返回 `{"ok":true,"machine_id":"..."}` |
| `GET /api/v1/nodes` | 节点列表，含 `online`、`has_credentials` 等视图字段，按心跳倒序 |
| `GET /api/v1/nodes/{id}` | 节点详情：凭据状态（不含密码/私钥）、最近 5 条报告摘要、最近 10 条执行历史 |
| `POST /api/v1/nodes/{id}/credentials` | 登记/更新 SSH 凭据：`{"username","auth_type":"password"|"key","password"|"private_key"}`，仅存本地 SQLite |
| `GET /api/v1/ws/ssh?node=<id>&user=&term=` | WebSocket 网页终端；`user` 为空时使用已登记用户名；`term` 默认 `xterm-256color` |
| `POST /api/v1/nodes/{id}/exec` | SSH 执行命令：`{"cmd":"aisuan collect --json","timeout_s":60}`（默认 60 秒、上限 600 秒），返回并入库 `{id,machine_id,cmd,exit_code,stdout,stderr,duration_ms,created_at}` |
| `GET /api/v1/nodes/{id}/exec` | 最近 20 条执行历史 |
| `GET /api/v1/nodes/{id}/files?path=` | SFTP 列目录（`path` 相对 SSH 用户家目录） |
| `POST /api/v1/nodes/{id}/files/upload` | multipart：`path`（可选，缺省用文件名）与 `file`；自动创建父目录，单文件上限 512 MiB |
| `GET /api/v1/nodes/{id}/files/download?path=` | 下载远端文件（仅普通文件，拒绝绝对路径与 `..` 越界） |
| `POST /api/v1/reports` | multipart：`machine_id` 与 `file`（tar.gz 证据包），校验 gzip/tar 合法性、拒绝越界路径，含 `evidence-package.json` 时校验为合法 JSON 并写入清单；返回报告记录 |
| `GET /api/v1/reports` | 报告列表（最近 100 条），含 `manifest` 摘要 |
| `GET /api/v1/reports/{id}` | 报告详情（含 `manifest`：`file_count`、`total_bytes`、`entries`、`has_evidence_package`、`evidence_package`） |
| `GET /api/v1/reports/{id}/download` | 下载报告 tar.gz 原文件 |
| `GET /api/v1/health` | 健康检查，返回服务端时间 |

示例：

```bash
# 1. 被测机上报心跳
curl -X POST http://127.0.0.1:8080/api/v1/beacon \
  -H 'Content-Type: application/json' \
  -d '{"machine_id":"gpu-01","hostname":"node01","ips":["192.168.1.101"],"os":"Ubuntu 24.04","sentinel_at":"2026-12-22T10:00:00+08:00"}'

# 2. 登记 SSH 凭据（密码；密钥则 auth_type=key + private_key）
curl -X POST http://127.0.0.1:8080/api/v1/nodes/gpu-01/credentials \
  -H 'Content-Type: application/json' \
  -d '{"username":"root","auth_type":"password","password":"<密码>"}'

# 3. 下发执行采集命令（返回 exit_code/stdout/stderr 并入库）
curl -X POST http://127.0.0.1:8080/api/v1/nodes/gpu-01/exec \
  -H 'Content-Type: application/json' \
  -d '{"cmd":"aisuan collect --json","timeout_s":120}'

# 4. 上传报告证据包（tar.gz，可含 evidence-package.json）
curl -X POST http://127.0.0.1:8080/api/v1/reports \
  -F machine_id=gpu-01 -F file=@evidence-package.tar.gz
```

WebSocket 协议：连接建立后客户端先发送 JSON 文本 `{"type":"resize","cols":120,"rows":40}`
（服务端据此以该尺寸申请 PTY），随后 `{"type":"data","data":"<键盘输入>"}`；服务端
以二进制帧转发远端 PTY 输出，以文本帧下发 `{"type":"pong"}`、`{"type":"exit"}`、
`{"type":"error","error":"..."}`。客户端也支持直接发送二进制帧作为输入。
`GET /api/v1/nodes/{id}/files` 的 `entries` 条目为
`{name,is_dir,size,mode,mod_time}`；上传/下载及 SFTP 的 `path` 均相对 SSH 用户的
家目录，绝对路径与 `..` 越界会被 400 拒绝。

## 与 aisuan agent / CLI 的配合

1. **节点上线**：被测机运行 `aisuan agent`（或手工 curl），周期性 `POST /api/v1/beacon`
   上报 `NodeReport`（machine_id、hostname、ips、os、sentinel_at）。列表页据此显示
   在线/离线（90 秒内收到心跳视为在线）。
2. **登记凭据**：在节点详情页填写 SSH 用户与密码（或私钥）。服务端只保存到本地
   SQLite（`ssh_credentials` 表），不写入日志、不在接口回显。
3. **远程操作**：Web 终端、下发执行（例如 `aisuan collect --json` 触发被测机采集，
   或后续 `second-collect`/`report` 命令）与 SFTP 文件管理均由服务端作为 SSH 客户端
   主动连接被测机（默认 22 端口；目标地址优先取上报 `ips` 的第一项，否则用 hostname）。
   执行结果自动写入 `exec_results`，可在详情页查看。
4. **证据包归档**：被测机完成报告后，由 agent（或人工脚本）将证据包 tar.gz 通过
   `POST /api/v1/reports` 推送（`machine_id` + `file`）。服务端校验归档合法性并解出
   `evidence-package.json` 摘要，报告页可查看清单与下载原件。证据包的判定内容不做
   任何自动修改。

## 数据与备份

- `--data-dir` 下的 `server.db`（及 WAL 文件 `server.db-wal`、`server.db-shm`）与
  `reports/` 目录构成全部状态；热备份请使用 SQLite 备份接口或短暂停机后复制整个目录。
- 目录权限初始化为 `0700`，新建数据库/报告文件 `0600`。删除数据目录即重置服务端
  （节点、凭据、执行历史与报告全部丢失）。
- 上传证据包上限 512 MiB；单个 `evidence-package.json` 上限 8 MiB；归档路径越界或
  包含链接/设备等非普通文件条目会被拒绝。

## 已知限制

- 无鉴权、无 TLS、无审计日志（基础版定位，后续版本再补）。
- 不校验 SSH 主机密钥（`InsecureIgnoreHostKey`）。
- SSH 端口固定 22，暂不支持节点级自定义端口/跳板机。
- 执行超时后仅关闭 SSH 会话（不保证远端进程组被强杀）；退出码非零的结果仍会入库并
  原样返回。
- 报告校验发生在完整落盘后，超限或损坏的归档会在临时文件阶段被清理。
