# 服务器端 Web 平台验收报告

- 验收日期：2026-12-24（Asia/Shanghai）
- 被测对象：服务器端 Web 后台「统一管理交付服务器平台」（`aisuan-gf`）
- 基线：`delivery` 分支，HEAD `327141d`（本次改动尚未提交，含新增文件）
- 验收方式：构建 + 单元/集成测试 + 真实进程 HTTP 接口实测 + RBAC 权限矩阵实测 + Playwright 无头浏览器截图
- 结论：**通过**。构建、测试、认证/RBAC、档位保护、审计留痕、六步流程与截图均符合设计文档与实现契约；已知边界见第 6 节。

---

## 1. 验收环境

| 项目 | 值 |
| --- | --- |
| 主机 | `aisuan`，Ubuntu 24.04.5 LTS |
| 局域网地址 | `10.10.0.24`（enp6s0），服务监听 `*:8765`，防火墙 inactive |
| 工具链 | Go 1.27.5，Node v26.15.1 |
| 服务端 | `/tmp/aisuan-gf`（由 HEAD 源码 + 最新前端 `dist` 构建），`--seed --listen :8765 --data-dir /tmp/aisuan-gf-data` |
| 数据 | 独立临时数据目录 `/tmp/aisuan-gf-data`（未触碰生产数据） |
| 浏览器 | Playwright Chromium headless，视口 1440×900 |
| 前端 | `web/`（Vue3 + Vite + Element Plus 2.14）构建产物内嵌进 Go 二进制 |

### 访问地址

- 本机/端口转发：`http://127.0.0.1:18765`（仅本机回环，SSH 本地转发）
- 局域网：`http://10.10.0.24:8765`
- 默认管理员：`admin / admin123`（首次启动 seed，登录后请修改密码）

## 2. 交付物

| 路径 | 内容 |
| --- | --- |
| `docs/superpowers/specs/2026-12-24-aisuan-web-platform-design.md` | 需求说明 + 设计要点（14 条已确认需求） |
| `docs/superpowers/specs/2026-12-24-web-platform-implementation-contract.md` | 实现契约（类型/接口/权限/白名单） |
| `acceptance/web-platform-acceptance/captures/` | 8 张 1440×900 验收截图 |
| `acceptance/web-platform-acceptance/scripts/shot.py` | Playwright 截图脚本，可复现 |
| 源码 | `internal/server/store.go`、`internal/gfserver/{auth,audit,delivery,tasks,presets,remote}.go`、`internal/contract/{beacon,progress}.go`、`internal/cli/agent_cmd.go`、`web/src/**` |

## 3. 构建与测试结果

```text
go build ./...   → 通过
go vet ./...     → 通过
go test ./...    → 15 个包全部 ok（internal/gfserver 10.295s，其余 cached）
npm run build    → vue-tsc --noEmit + vite build 通过（仅有包体积 warning）
```

测试覆盖：

- 持久层：用户/审计/步骤/任务/档位 CRUD、`ErrNotFound`、preset JSON 往返、步骤 upsert 覆盖、审计过滤。
- HTTP 层：登录/登出/me、401/403 权限矩阵、用户 CRUD + 审计过滤、档位 CRUD + 内置保护、步骤列表/run/复核/审计。
- 远端编排：SSH 白名单单元测试（含 plan 路径/任务 ID 校验）、内存 SFTP + 假 SSH 端到端（创建目录、上传 `stress-plan.json`、`--detach` + 轮询、同步回退、取消）。
- 节点心跳：idle / delivery 分区 / stress 运行中 `Progress`、JSON `omitempty` 兼容、HTTP 往返。
- 前端：`vue-tsc` 类型检查通过。

## 4. 接口与权限实测

### 4.1 认证

| 检查 | 结果 |
| --- | --- |
| 未登录 `GET /api/v1/users` | 401 |
| `POST /api/v1/auth/login`（admin/admin123） | 200，返回 token/role/username |
| `GET /api/v1/auth/me` | 200，返回当前用户 |
| `GET /api/v1/health` | 200（公开） |

### 4.2 RBAC 矩阵（实测 HTTP 状态）

| 端点 \ 角色 | admin | operator | reviewer | viewer |
| --- | --- | --- | --- | --- |
| GET /api/v1/nodes | 200 | 200 | 200 | 200 |
| GET /api/v1/presets | 200 | 200 | 200 | 200 |
| GET /api/v1/users | 200 | 403 | 403 | 403 |
| GET /api/v1/audit | 200 | 403 | 403 | — |
| POST /api/v1/presets | 200 | 403 | 200 | — |
| POST /api/v1/users | 200 | 403 | 403 | — |

> 200 表示成功访问/创建；`—` 未单独复测，但同一 `requireRole` 中间件保护。

### 4.3 业务数据实测

- `GET /api/v1/nodes`：返回 7 台种子机器（6 在线 + 1 离线），含 `has_credentials` 标记。
- `GET /api/v1/presets`：返回内置三档 `burn-30m`、`full-delivery`、`burn-24h`。
- `DELETE /api/v1/presets/burn-30m`：400 `内置档位禁止删除：burn-30m`。
- `GET /api/v1/nodes/srv-gpu-001/steps`：返回六步且均为 `pending`。
- `POST /api/v1/nodes/srv-gpu-001/steps/precheck/run`（未登记 SSH 凭据）：400 `该节点尚未登记 SSH 凭据，无法执行流程步骤`。
- `GET /api/v1/audit`：记录 login / user.create / preset.create 等动作，支持 actor/action/limit 过滤。
- 创建 viewer/operator/reviewer 账号成功；删除内置档位被拒；账号删除与最后一名管理员保护有测试覆盖。

## 5. 截图索引（`captures/`，共 8 张）

| 截图 | 界面 |
| --- | --- |
| `01-login.png` | 登录页 |
| `02-dashboard.png` | 仪表盘（统计卡/最近报告/任务动态） |
| `03-nodes.png` | 机器列表（在线/离线） |
| `04-presets.png` | 压测档位管理（内置三档） |
| `05-audit.png` | 审计记录 |
| `06-users.png` | 账号管理（admin） |
| `07-node-delivery.png` | 单台机器交付六步流程（`nodes/:id/delivery`） |
| `08-tasks.png` | 后台任务列表 |

截图使用 Playwright 无头 Chromium 自动登录 `admin` 后逐页截取，均为 1440×900。

## 6. 已知偏差与验收边界

1. **状态常量命名**：契约中 `DeliveryStep` 与 `StepStatus` 同名 `StepReview`，Go 同包冲突，store-layer 将状态常量改为 `StepReviewPending`（值仍为 `"review"`），已同步给 backend-http；对外接口字段无变化。
2. **`/api/v1/beacon` 保持公开**：节点心跳无人类会话；其余端点（除 `/health`、`/auth/login`）均需登录。
3. **远端 `--plan` 不支持 `--detach/--json`**：服务端按白名单下发 detach 命令，识别为计划模式不支持时自动回退为同步执行并标注。该路径由假 SSH 端到端测试覆盖。
4. **无真实 GPU 目标机**：本次验收在演示/隔离数据上进行，未执行真实压测/采集/SSH 远程执行；这些路径由单元测试与内存假 SSH 端到端测试覆盖，真实机器上的端到端压测待后续接入目标机后补充。
5. **默认管理员密码**：`admin123` 仅用于首次启动 seed，生产部署应尽快修改。

## 7. 复现步骤

以下命令在验收宿主 `/root/cli-aisuan` 下执行，始终使用独立临时数据目录：

```bash
# 1) 构建前端并内嵌
cd /root/cli-aisuan/web
npm run build

# 2) 构建服务端
cd /root/cli-aisuan
go build -o /tmp/aisuan-gf ./cmd/aisuan-gf

# 3) 运行测试
go build ./...
go vet ./...
go test ./...

# 4) 启动演示实例
rm -rf /tmp/aisuan-gf-data
/tmp/aisuan-gf --seed --listen :8765 --data-dir /tmp/aisuan-gf-data

# 5) 健康检查与登录
curl -s http://127.0.0.1:8765/api/v1/health
TOKEN=$(curl -s -X POST http://127.0.0.1:8765/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"admin123"}' \
  | sed -n 's/.*"token":"\([^"]*\)".*/\1/p')
curl -s http://127.0.0.1:8765/api/v1/presets -H "Authorization: Bearer $TOKEN"

# 6) 重新截图
python3 acceptance/web-platform-acceptance/scripts/shot.py
```

局域网访问：`http://10.10.0.24:8765`（本机端口转发 `127.0.0.1:18765` 仅本机可用）。

## 8. 结论

**通过。** 服务器端 Web 后台第一版（单台机器交付全流程已可见、可控、可归档、可审计）达成设计目标；批量管理、公司统一登录、多节点调度与离线安装包等按设计边界留待后续里程碑。
