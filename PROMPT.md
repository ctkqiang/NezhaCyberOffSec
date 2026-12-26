# 哪吒网络安全红队（bas-engine）完整构建提示词

## 0. 产品定位

- 应用名：**哪吒网络安全红队**，Go 模块名 `bas-engine`。
- 定位：面向**授权、限时**安全验证的私有红队指挥控制台，内置检测缺口关联分析。
- 架构：事件溯源（Event Sourcing）+ 多智能体（DeepSeek）+ Gin/Vue 管理界面 + gRPC 核心服务。
- 全部用户可见内容使用简体中文：界面、CLI、日志、错误消息、文档。

## 1. 范围红线（不可协商）

1. 本任务只实现**控制平面**：事件存储、策略闸门、规划器、关联器、桩执行器、投影、界面与 API。
2. **不得生成或实现**：漏洞利用代码、漏洞扫描器、规避逻辑、真实攻击执行、任意命令执行、shell 脚本生成、原始攻击载荷。
3. 执行器第一版**只有安全桩**：不发起真实网络请求，只返回确定性的安全回执。
4. 产品形态可以借鉴 ARTEX 的「规划 → 执行 → 证据 → 自适应复测」与专业面板体验，但**不复制其源码或界面**；所有代码原创。
5. 代码风格参考 ctkqiang/PwnCamera 与 ctkqiang/AnYan 的工程组织与中文产品风格，同样不复制源码。

## 2. 已确认的决策

| 编号 | 决策 |
| --- | --- |
| D1 | 事件必须持久化。项目根目录 `config.yaml` 由用户选择 `sqlite` 或 `postgres`。SQLite 使用纯 Go 驱动，PostgreSQL 使用 `pgx`。 |
| D2 | 由 Gin 提供 Vue 3 管理界面；Vue 通过 Gin 的 JSON API 交互；Gin 通过 gRPC 调用核心引擎；CLI 使用同一套 gRPC 服务。 |
| D3 | 仅限本机使用：HTTP 与 gRPC 只监听回环地址，不需要登录。 |
| D4 | 正常模式必须配置 `DEEPSEEK_API_KEY` 与 `DEEPSEEK_MODEL`，缺失则拒绝启动；不做自动降级或离线演示模式。 |
| D5 | 规划器只允许提出三种声明式步骤类型：`http_baseline`、`dns_baseline`、`tls_baseline`；禁止脚本、原始请求体、任意请求头、攻击载荷字段。 |
| D6 | 策略拒绝只停止当前步骤（记录 `step.rejected`），运行继续；额度耗尽或 kill switch 才终止整个运行。 |
| D7 | 默认额度：每个运行最多 **30** 个获批步骤，每分钟最多 **5** 个；`config.yaml` 可修改，授权配置可覆盖。 |
| D8 | 允许列表默认精确匹配域名；子域必须显式写 `*.example.com`；CIDR 按真实 IP 包含关系校验。 |
| D9 | 界面必须是产品级专业体验，视觉与信息架构原创，不照搬 ARTEX。 |
| D10 | 项目完全中文；Go 标识符、事件名、线协议字段保留英文；**源码零注释**（包括 GoDoc，生成文件亦在提交前清理注释）。 |

### 未确认项按以下默认执行

- 关联判定：每个 `step.completed` 在关联窗口（默认 2 分钟，可配置）内按 `run_id + step_id` 匹配警报：0 条为 `missed`，恰好 1 条为 `detected`，2 条及以上为 `noisy`。
- `findings` 只投影 `missed` 与 `noisy` 检测缺口；`coverage` 统计三类计数。
- 桩执行器在必需的两个归因头之外，额外携带 `X-Pentest-Step-ID` 与 `X-Pentest-Timestamp`，签名覆盖运行 ID、步骤 ID、时间戳、方法、路径与请求体 SHA-256，防止跨步骤重放。
- HMAC 密钥来自环境变量 `BAS_HMAC_SECRET`，绝不写入事件、配置、日志或界面。

## 3. 硬性架构约束

1. **事件溯源写侧**：追加式事件存储 + 乐观并发（`stream_id` + `expected_version`）。所有状态变更只能通过类型化领域事件。
2. **子代理无权执行**：planner、correlator 等子代理只消费事件、产出提案/命令，**绝不直接执行动作、绝不直接写存储**。唯一写入者是应用命令服务。
3. **失效关闭策略闸门**：任何来源（含测试替身）的 `StepProposal` 都必须先经过 `internal/policy.Gate` 才能追加 `step.approved`。任一检查失败即追加 `step.rejected`（含原因码与中文原因），该步骤绝不执行。
4. **LLM 层**：`internal/llm.Provider` 接口 + DeepSeek OpenAI 兼容客户端（`https://api.deepseek.com`），密钥/模型来自环境变量；所有子代理输出必须通过严格的 JSON Schema 本地校验，拒绝格式错误与未知字段。
5. **确定性**：领域层时间、随机数全部依赖注入；事件载荷不写「当前时间」；重放与投影必须可确定性重建。

## 4. 目录结构

```
cmd/engine/main.go                启动 Gin + gRPC + 总线 + 代理 + 优雅停机/kill switch
cmd/replay/main.go                按 run_id 重放流并确定性重建投影（不启动网络/LLM/总线）
internal/eventstore/              Event、Store 接口、内存实现、SQL 实现（sqlite/pg）、migrations/001_events.sql
internal/domain/                  Engagement、Run 聚合；Apply(Event) 水合；命令处理器
internal/policy/                  Gate：允许列表、UTC 时间窗、所有权、额度/速率、kill switch
internal/llm/                     Provider 接口、DeepSeekClient、严格 JSON Schema 校验
internal/agents/planner/          调用 Provider 生成 StepProposal，消费回执/拒绝原因自适应复测
internal/agents/correlator/       将 step.completed 与导入遥测匹配，产出 telemetry.correlated
internal/runners/                 Executor 接口 + StubExecutor（归因头 + HMAC-SHA256）
internal/projections/             timeline、findings、coverage 幂等读模型
internal/bus/                     内存通道事件总线
internal/grpcapi/                 protobuf 定义、生成代码、gRPC 服务实现
internal/httpapi/                 Gin 路由，转发到 gRPC 核心服务
web/                              Vue 3 管理界面（构建产物由 go:embed 内嵌）
proto/                            引擎 gRPC 服务定义
migrations/ 或 internal/eventstore/migrations/  PostgreSQL 与 SQLite 迁移脚本
config.yaml                       数据库选择与运行参数
README.md                         中文说明文档
```

## 5. 事件目录（类型化领域事件）

| 事件类型 | 关键字段 |
| --- | --- |
| `engagement.scope_verified` | engagement_id、allowlist（domain/cidr）、window{start,end}（UTC RFC3339）、ownership_verified、max_steps、max_steps_per_minute、verified_at |
| `run.created` | run_id、engagement_id、授权范围快照（保证 run 流可独立重放）、created_at |
| `step.proposed` | run_id、step_id、proposal_id、agent、action、target、rationale、expected_signals、proposed_at |
| `step.approved` | run_id、step_id、approved_at、gate 判定摘要 |
| `step.rejected` | run_id、step_id、proposal_id、reason_code、reason_zh、rejected_at |
| `step.completed` | run_id、step_id、completed_at、receipt{status、elapsed_ms、simulated:true} |
| `telemetry.imported` | run_id、alert_id、step_id（可选）、observed_at、source、rule、message |
| `telemetry.correlated` | run_id、step_id、alert_ids、classification（detected/missed/noisy）、window、correlated_at |
| `run.stopped` | run_id、reason（kill_switch/budget_exhausted/manual/shutdown）、stopped_at |

- 流约定：`engagement:{id}` 与 `run:{id}`。run 流第一条事件必须是 `run.created` 并携带范围快照，`cmd/replay` 只重放该流即可得到完整投影。
- 事件全局唯一 ID、流版本从 1 开始；新流 `expected_version = 0`。

## 6. 领域与写入路径

- 命令服务是唯一写入者，编排流程：校验命令 → 聚合 `Apply` 水合当前状态 → 产生领域事件 → `Store.Append(ctx, stream, expectedVersion, events)` → 成功后发布到总线 → 投影与代理消费。
- 版本冲突返回可识别的 `ErrVersionConflict`，上层重试或失败关闭。
- 执行器只有在 `step.approved` 持久化之后才会被调用；审批后、执行前再次检查 kill switch 与时间窗。
- 子代理接口只接收事件与只读投影，返回值只能是提案/命令对象，不持有 Store 或 Executor。

## 7. 策略闸门（internal/policy）

依次检查，任一失败即拒绝（失效关闭）：

1. kill-switch：根上下文已取消 → 拒绝并终止运行。
2. 所有权验证：`ownership_verified` 必须为真。
3. 目标允许列表：域名默认精确匹配，子域必须显式 `*.` 前缀；CIDR 必须为合法网段且目标 IP 真包含于网段，拒绝字符串绕过。
4. UTC 时间窗：当前 UTC 时间必须在活跃窗口内（开始含、结束不含）。
5. 额度/速率：本运行已获批步骤 < 30；滑动 1 分钟窗口内已获批步骤 < 5。

拒绝时追加 `step.rejected`，中文原因 + 稳定原因码；额度耗尽与 kill switch 追加 `run.stopped`。时钟通过接口注入以便测试。

## 8. LLM 层（internal/llm）

- `Provider` 接口；`DeepSeekClient` 使用标准库 HTTP 客户端调用 OpenAI 兼容 `/chat/completions`，启用 JSON 输出模式，可配置超时（默认 30 秒）与响应大小上限。
- 环境变量：`DEEPSEEK_API_KEY`（必须）、`DEEPSEEK_MODEL`（必须）；密钥只进入请求头，绝不进入事件/日志/错误/界面。
- 每个代理输出配封闭 JSON Schema：必填、类型、枚举、长度与数量上限全部校验；未知字段、重复字段、尾随内容一律拒绝。
- 模型输出始终视为不可信数据；planner 只接收脱敏后的结构化运行摘要。

## 9. 代理行为

### planner

- 输入：脱敏的运行摘要 + 最近事件（`step.completed` 回执、`step.rejected` 原因）。
- 输出：一组经过严格校验的 `StepProposal`，`action` 只能是 `http_baseline` / `dns_baseline` / `tls_baseline`，字段仅限 target、rationale、expected_signals。
- 自适应复测：读取失败/拒绝原因后可提出**不同基线类型**的修订提案；修订提案是新的 proposal/step，必须重新过闸门并消耗剩余额度，绝不绕过闸门或复用已执行步骤。

### correlator

- 纯确定性匹配，不调用 LLM：把 `step.completed` 与 `telemetry.imported` 按 `run_id + step_id` 在关联窗口内匹配。
- 产出 `telemetry.correlated`：0 条 `missed`、1 条 `detected`、≥2 条 `noisy`；无法归因的背景警报只统计、不归因。

## 10. 执行器与归因签名（internal/runners）

- `Executor` 接口：`Execute(ctx, ApprovedStep) (Receipt, error)`。
- `StubExecutor`：纯内存确定性回执，不发起任何真实网络请求。
- 构造的调用上下文必须携带：
  - `X-Pentest-Run-ID`（必需）
  - `X-Pentest-Signature`（必需，HMAC-SHA256）
  - `X-Pentest-Step-ID`、`X-Pentest-Timestamp`（防重放）
- 签名规范串：`run_id + "\n" + step_id + "\n" + timestamp + "\n" + method + "\n" + path + "\n" + sha256(body)`；密钥仅来自 `BAS_HMAC_SECRET`。

## 11. gRPC 与 Gin API

- `proto/engine/v1/engine.proto` 定义核心服务：ListRuns、CreateRun、ListSteps、ApproveStep、ImportTelemetry、TriggerKillSwitch、StreamEvents（服务端流）。
- gRPC 服务监听 `127.0.0.1`；Gin 作为网关转发到 gRPC 核心服务；CLI 直接使用同一 gRPC 客户端。
- Gin REST（JSON，全中文响应）示例：`/api/v1/runs`、`/api/v1/runs/{id}/steps`、`/api/v1/telemetry`、`/api/v1/kill-switch`、`/api/v1/events`（SSE 事件流）、`/api/v1/projections/{timeline|findings|coverage}`。
- 仅监听回环地址，不暴露局域网/公网。

## 12. Vue 管理界面（web/）

产品级中文控制台，原创视觉设计，包含：

- 仪表盘：运行列表、状态、覆盖统计、额度使用。
- 运行详情：时间线（提案→批准→执行回执→关联结果），自适应复测链条可视化。
- 步骤详情：提案字段、闸门判定、拒绝原因、桩回执。
- 发现：`missed` / `noisy` 检测缺口及关联警报。
- 覆盖：`detected` / `missed` / `noisy` 计数。
- 控制：kill switch 按钮、终止确认、运行状态展示。

## 13. 配置与环境变量

`config.yaml`（项目根目录，用户设置）：

```yaml
database:
  driver: sqlite        # sqlite | postgres
  sqlite:
    path: data/bas.db
  postgres:
    dsn_env: BAS_POSTGRES_DSN
policy:
  max_steps_per_run: 30
  max_steps_per_minute: 5
correlation:
  window: 2m
server:
  http: 127.0.0.1:8080
  grpc: 127.0.0.1:9090
```

环境变量（密钥不进配置文件）：`DEEPSEEK_API_KEY`、`DEEPSEEK_MODEL`、`DEEPSEEK_TIMEOUT`（可选）、`BAS_HMAC_SECRET`、`BAS_POSTGRES_DSN`（可选）。

## 14. 测试与验收

表驱动单元测试必须覆盖：

1. 事件存储乐观并发冲突（`internal/eventstore`）。
2. 策略闸门拒绝：时间窗过期、目标超出范围、缺少所有权验证、额度耗尽（`internal/policy`）。
3. 投影确定性重放与重复投递幂等（`internal/projections`）。
4. 附加：LLM 严格 JSON 校验拒绝未知字段、HMAC 签名、planner 自适应复测（模拟 Provider）、correlator 分类、kill switch 行为。

验收命令与标准：

- `go build ./...` 通过。
- `go test -race ./...` 全部通过（需报告真实结果）。
- `go vet ./...` 无告警（需报告真实结果）。
- `go run ./cmd/engine serve` 使用 SQLite 可启动，浏览器打开中文控制台；缺失密钥时拒绝启动。
- `go run ./cmd/replay <run_id>` 重放结果与在线投影完全一致。
- 触发 kill switch 后：不再批准新步骤，在途执行取消，UI 显示已终止。
- 全链路验证：创建授权运行 → planner 提出三类基线步骤 → 闸门拒绝越界/过期/超额度提案 → 桩回执写入 → 关联器产出 detected/missed/noisy → 投影与界面展示。

## 15. 交付物

1. 上述完整 Go 模块与 Vue 工程，代码可编译、可运行。
2. 中文 README：定位、授权边界、环境变量、配置、启动方式、事件流说明、当前仅桩执行器的明确限制。
3. 测试结果总结：`go test -race ./...` 与 `go vet ./...` 的真实输出摘要。
4. 界面截图或可访问入口说明。
