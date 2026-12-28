<div align="center">

<img src="docs/assets/logo.svg" width="112" height="112" alt="哪吒网络安全红队徽记" />

# 哪吒网络安全红队 · 授权红队指挥控制台

**授权之内，步步留痕**

![Go](https://img.shields.io/badge/Go-1.27+-15111b?style=flat-square&logo=go&logoColor=f0d39c&labelColor=c9371e)
![Gin + gRPC](https://img.shields.io/badge/API-Gin%20%2B%20gRPC-15111b?style=flat-square&labelColor=b8321c)
![Vue 3](https://img.shields.io/badge/Console-Vue%203%20(go%3Aembed)-15111b?style=flat-square&logo=vue.js&logoColor=199e70&labelColor=241926)
![Storage](https://img.shields.io/badge/Storage-SQLite%20%7C%20PostgreSQL-15111b?style=flat-square&labelColor=241926)
![Architecture](https://img.shields.io/badge/Architecture-Event%20Sourcing-15111b?style=flat-square&labelColor=e2b25c)
![Policy Gate](https://img.shields.io/badge/Policy%20Gate-Fail--Closed-15111b?style=flat-square&labelColor=c9371e)
![Language](https://img.shields.io/badge/Language-简体中文-15111b?style=flat-square&labelColor=241926)

[范围红线](#范围红线) · [快速开始](#快速开始) · [配置说明](#配置说明) · [架构概览](#架构概览) · [领域事件](#领域事件目录) · [策略闸门](#策略闸门) · [接口说明](#grpc-接口) · [界面截图](#界面截图) · [测试与验收](#测试与验收) · [已知限制](#已知限制)

</div>

---

面向授权、限时安全验证的私有红队指挥控制台。系统以事件溯源为核心，围绕「授权范围 → 规划提案 → 策略闸门 → 安全桩执行 → 遥测关联 → 投影与控制台展示」构建可审计、可重放、可终止的完整控制闭环。

全部用户可见内容（控制台界面、CLI 输出、日志、错误消息、文档）均为简体中文；Go 标识符、领域事件名与线协议字段保留英文。

<div align="center">
  <a href="docs/screenshots/01-dashboard.png">
    <img src="docs/screenshots/01-dashboard.png" alt="哪吒网络安全红队 · 授权红队指挥控制台仪表盘总览" width="100%" />
  </a>
  <br />
  <sub>控制台仪表盘总览（本地验收会话实拍，更多页面见下方「<a href="#界面截图">界面截图</a>」）</sub>
</div>

---

## 范围红线

> [!IMPORTANT]
> 本项目默认仍只实现控制平面，遵守以下边界：
>
> - 默认执行模式 `stub`：不生成、不实现任何漏洞利用代码、规避逻辑，第一版执行器只有安全桩 `StubExecutor`，不发起任何真实网络请求。
> - 显式开启 `executor.mode: real` 后，允许真实工具编排：只执行**检测类**动作（端口扫描、指纹识别、CVE 模板扫描、SQLi/XSS 检测等），不生成利用载荷、不执行 exploit。
> - **利用类**动作（如 `cred_brute`）默认被拒绝（fail-closed）；仅当 `exploitation.auto_confirm: true` 时才放行，且仍受全部策略闸门与 Kill switch 约束。
> - 不提供任意命令执行：真实执行器按注册表**参数模板**构造 argv（白名单参数 + 占位符展开），直接进程调用，绝不拼接 shell 字符串。
> - 缺失工具可**自动安装到运行级临时前缀**（`go install`/`pip`/`brew`/GitHub Release 官方源），运行结束自动删除，只清理自己安装的内容。
> - 规划子代理只允许提出注册表内的能力（stub 模式仅 `http_baseline`、`dns_baseline`、`tls_baseline` 三种）。
> - 没有自动降级模式或离线演示模式；缺少必需密钥时服务拒绝启动。
> - 仅监听本机回环地址，不提供登录鉴权，定位为本地私有指挥台。

## 快速开始

### 1. 准备环境变量

| 环境变量 | 是否必需 | 说明 |
| --- | --- | --- |
| `DEEPSEEK_API_KEY` | 必需（`serve`） | DeepSeek API 密钥，仅通过 `Authorization: Bearer` 请求头发送，绝不写入事件、配置、日志、错误或界面 |
| `DEEPSEEK_MODEL` | 必需（`serve`） | DeepSeek 模型名 |
| `BAS_HMAC_SECRET` | 必需（`serve`） | 桩执行器归因签名密钥，绝不写入事件、配置、日志、错误或界面 |
| `DEEPSEEK_TIMEOUT` | 可选 | 模型调用超时，支持 `30s` 或 `45`（秒），默认 `30s` |
| `DEEPSEEK_BASE_URL` | 可选 | 模型服务地址，仅用于兼容网关或本地测试，默认 `https://api.deepseek.com` |
| `BAS_POSTGRES_DSN` | 条件必需 | `database.driver` 为 `postgres` 时提供的 PostgreSQL 连接串 |
| `BAS_GRPC_ADDR` | 可选（CLI） | CLI 子命令连接的核心引擎 gRPC 地址，默认 `127.0.0.1:9090` |

> [!WARNING]
> 缺少 `DEEPSEEK_API_KEY`、`DEEPSEEK_MODEL` 或 `BAS_HMAC_SECRET` 时，`serve` 会输出中文原因并以非零状态码退出，不会启动控制台。

### 2. 启动服务

```bash
export DEEPSEEK_API_KEY="你的 DeepSeek 密钥"
export DEEPSEEK_MODEL="deepseek-chat"
export BAS_HMAC_SECRET="本地随机会话密钥"

go run ./cmd/engine serve
```

或使用 Make 一键启动（自动检查环境变量、自动补全本地归因密钥、显示控制台地址；`bin/engine` 过期时自动重建，前端改动也会触发重建）：

```bash
make run            # 启动控制台
make stop           # 优雅停止（SIGTERM，端口取自 config.yaml 的 server.http）
```

启动成功后会输出中文启动信息与控制台地址（默认 `http://127.0.0.1:8080`），gRPC 核心服务默认监听 `127.0.0.1:9090`，事件默认持久化到 SQLite 文件 `data/bas.db`。收到 `SIGINT`/`SIGTERM` 时，服务会先终止活跃运行并写入 `run.stopped(shutdown)` 事件、结束 SSE 长连接，然后安全退出。

### 3. 使用 CLI 驱动全链路

另开终端，通过 CLI 子命令调用同一套 gRPC 服务：

```bash
go run ./cmd/engine status

go run ./cmd/engine create-run \
  --engagement ENG-2026-001 \
  --targets "example.com,*.example.org,10.0.0.0/8" \
  --window-start "2026-07-01T09:00:00Z" \
  --window-end "2026-07-01T12:00:00Z" \
  --ownership-verified \
  --max-steps 30 \
  --max-per-minute 5

go run ./cmd/engine runs
go run ./cmd/engine run run-1
go run ./cmd/engine steps run-1

go run ./cmd/engine restart --run run-1
go run ./cmd/engine restart --run run-1 --window-start "2026-07-01T14:00:00Z" --window-end "2026-07-01T16:00:00Z"

go run ./cmd/engine telemetry \
  --run run-1 \
  --alert alert-1001 \
  --step step-1 \
  --observed-at now \
  --source ids \
  --rule baseline-response \
  --message "检测到基线 HTTP 请求"

go run ./cmd/engine projections coverage --run run-1
go run ./cmd/engine projections findings --run run-1
go run ./cmd/engine projections timeline --run run-1

go run ./cmd/engine stream --run run-1

go run ./cmd/engine kill-switch --run run-1 --confirm
go run ./cmd/engine kill-switch --confirm
```

CLI 子命令名须位于参数首位；子命令内部的 flag 与位置参数支持任意顺序，例如 `go run ./cmd/engine steps <run_id> --grpc 127.0.0.1:9090` 与 `go run ./cmd/engine steps --grpc 127.0.0.1:9090 <run_id>` 等价。

### 4. 离线重放并与在线投影比对

```bash
go run ./cmd/replay run-1
go run ./cmd/replay --compare http://127.0.0.1:8080 run-1
```

`replay` 读取事件存储中 `run:<run_id>` 流，校验首条事件必须为 `run.created`、版本从 1 连续递增，并校验运行聚合水合成功，随后用全新的投影注册表重放该运行的事件。输出包含 `run_id`、`event_count`、`timeline`、`findings`、`coverage`。传入 `--compare` 时，会与在线控制台的 `/api/v1/projections/{timeline|findings|coverage}?run_id=...` 逐项做 JSON 语义比对，一致时在标准错误输出「比对通过：重放结果与在线投影完全一致（timeline、findings、coverage）」。

## 配置说明

根目录 `config.yaml`：

```yaml
database:
  driver: sqlite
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
executor:
  mode: real
  timeout: 10m
  artifact_dir: data/artifacts
  tool_prefix: data/runs
  wordlist: ""
  auto_provision: true
exploitation:
  auto_confirm: false
```

- `database.driver` 仅支持 `sqlite`（纯 Go 驱动 `modernc.org/sqlite`）或 `postgres`（`pgx/v5`）。
- `policy.max_steps_per_run` 与 `policy.max_steps_per_minute` 取值范围为 1 到 1000，默认 30 与 5；创建运行时可通过 `max_steps`、`max_steps_per_minute` 覆盖（0 表示使用配置默认值）。
- `correlation.window` 为大于 0 的时长，默认 `2m`。
- `server.http` 与 `server.grpc` 仅允许监听回环地址（`127.0.0.1`、`::1`、`localhost` 或回环网段地址），端口范围 1 到 65535。
- `executor.mode` 仅支持 `stub` 或 `real`（仓库随附配置默认 `real`）；`real` 启动时盘点本机工具环境（PATH + 常见目录），并把清单快照写入 `toolbox.inventoried` 事件。
- `executor.timeout` 为单步骤执行超时（真实模式），`executor.artifact_dir` 为输出落盘根目录（真实模式）。
- `executor.tool_prefix` 为每运行临时工具前缀基目录：实际前缀为 `<tool_prefix>/<run_id>/toolbin`，运行结束自动删除。
- `executor.wordlist` 为目录枚举（`dir_brute`）使用的词表路径，可为空（为空时该能力执行会以中文原因失败并触发自适应复测）。
- `executor.auto_provision` 为 `true`（仓库随附默认）时，缺失工具在步骤执行前按注册表配方自动安装（仅安装到临时前缀；`brew` 安装的公式在清理时 `brew uninstall`），安装开始与完成分别写入 `toolbox.provisioning` 与 `toolbox.provisioned`。
- `exploitation.auto_confirm` 为 `true` 时利用类步骤免人工确认；默认 `false`，利用类步骤一律以 `confirmation_required` 拒绝（fail-closed）。
- 配置文件启用严格字段校验，未知字段、类型错误或非法取值均会以中文错误拒绝加载。

## 架构概览

```mermaid
flowchart TD
    UI["Vue 3 管理界面（内嵌 web/dist）"] -->|"HTTP / SSE"| GIN["Gin 控制面（internal/httpapi）"]
    GIN -->|"gRPC"| GRPC["gRPC 核心服务（internal/grpcapi）"]
    GRPC --> SVC["应用命令服务 app.Service（唯一事件写入者）"]
    SVC -->|"乐观并发追加"| ES[("事件存储 eventstore · Memory / SQLite / PostgreSQL")]
    SVC -->|"总线发布"| BUS["事件总线 bus"]
    BUS --> ENG["核心引擎 app.Engine"]
    ENG --> PROJ["投影注册表 projections（timeline / findings / coverage）"]
    ENG --> PLAN["规划子代理 planner → DeepSeek（严格 JSON Schema + 能力目录）"]
    ENG --> GATE["策略闸门 policy.Gate（失效关闭）"]
    ENG -->|"stub 模式"| STUB["安全桩 StubExecutor（HMAC 归因）"]
    ENG -->|"real 模式"| CMD["命令执行器 runners.CommandExecutor（模板展开 · 进程组击杀 · 产物落盘）"]
    CMD --> TOOL["工具链 toolbox（盘点 → 能力解析 → 自动安装 → 清理）"]
    ENG --> CORR["关联器 correlator（missed / detected / noisy）"]
```

核心约束：

- **事件溯源与乐观并发**：所有状态变更都通过类型化领域事件追加到事件流，写入时携带 `stream_id` 与 `expected_version`；发生版本冲突时返回中文版本冲突错误，不覆盖历史。流版本从 1 开始，新流使用 `expected_version=0`。
- **唯一写入者**：子代理（planner、correlator）不持有事件存储写权限或执行权限，所有事件由应用命令服务 `internal/app.Service` 追加。服务内使用互斥锁序列化写入与发布，并保证事件全局唯一 ID。
- **失效关闭策略闸门**：任何来源的步骤提案在进入执行前，都必须先经过 `internal/policy.Gate` 评估；只有评估通过才追加 `step.approved`，否则追加 `step.rejected`。
- **确定性重放**：领域层时间、ID 与随机源均通过依赖注入提供，事件载荷不写入「当前时间」，投影重放可确定性重建；投影按事件 ID 去重，重复投递保持幂等。
- **纯 Go SQLite**：`modernc.org/sqlite` 无需 CGO；SQLite 使用 WAL、单写连接与忙超时；PostgreSQL 将唯一约束冲突（SQLSTATE 23505）转换为版本冲突错误。

## 目录结构

```text
cmd/engine/                  核心服务与 CLI 入口（serve、status、runs、create-run、approve、plan、telemetry、kill-switch、stream、projections 等）
cmd/replay/                  离线事件重放入口（支持 --compare 在线比对）
config.yaml                  根配置
migrations/sqlite/           SQLite 事件表迁移
migrations/postgres/         PostgreSQL 事件表迁移
proto/engine/v1/engine.proto gRPC 服务定义
buf.yaml、buf.gen.yaml       protobuf 生成配置
internal/eventstore/         事件模型、存储接口、内存存储、SQL 存储（SQLite/PostgreSQL）
internal/domain/             领域事件、运行聚合、授权范围与事件水合
internal/policy/             允许列表规范化与匹配、策略闸门
internal/llm/                LLM 提供方接口、DeepSeek OpenAI 兼容客户端、严格 JSON Schema 校验器
internal/agents/planner/     规划子代理（声明式步骤提案、自适应复测）
internal/agents/correlator/  关联器（窗口内警报分类）
internal/runners/            执行器接口、安全桩执行器、真实命令执行器（模板展开、进程组击杀）、HMAC 归因签名
internal/toolbox/            工具注册表、环境盘点、能力解析与回退、自动安装（go/pip/brew/GitHub Release）与清理
internal/projections/        时间线、发现、覆盖投影注册表
internal/bus/                进程内事件总线（慢消费者不阻塞发布、载荷隔离）
internal/config/             配置加载与校验
internal/app/                应用命令服务、核心引擎（自动审批、执行、关联、复测调度）
internal/grpcapi/            gRPC 服务实现与 protobuf 生成代码
internal/httpapi/            Gin REST API、SSE 事件流、内嵌静态资源服务
internal/grpcapi/pb/         protobuf 生成代码
web/                         Vue 3 + Vite 管理界面源码与构建产物（go:embed 内嵌）
docs/assets/                 项目品牌徽记资源（logo.svg）
docs/screenshots/            验收界面截图（README「界面截图」章节引用）
```

## 领域事件目录

运行事件流标识为 `run:<run_id>`，授权事件流标识为 `engagement:<engagement_id>`。`run:<run_id>` 流的第一条事件必须为 `run.created`，并携带完整的授权范围快照。事件 ID 全局唯一。

| 事件 | 触发时机 | 关键载荷字段 |
| --- | --- | --- |
| `engagement.scope_verified` | 创建授权运行并登记授权范围 | `engagement_id`、`allowlist`、`window`、`ownership_verified`、`max_steps`、`max_steps_per_minute`、`verified_at` |
| `run.created` | 创建运行 | `run_id`、`engagement_id`、`scope`、`created_at` |
| `step.proposed` | 规划子代理提出提案或手动提议 | `run_id`、`step_id`、`proposal_id`、`agent`、`action`、`target`、`rationale`、`expected_signals`、`proposed_at`、`revises_step_id`（可选） |
| `step.approved` | 策略闸门放行 | `run_id`、`step_id`、`approved_at`、`gate`（批准计数、额度、每分钟计数、检查时间） |
| `step.rejected` | 策略闸门拒绝或执行前复核过期 | `run_id`、`step_id`、`proposal_id`、`reason_code`、`reason_zh`、`rejected_at` |
| `step.executing` | 真实执行器即将启动工具 | `run_id`、`step_id`、`tool`、`capability`、`target`、`argv`（参数摘要）、`started_at` |
| `step.output` | 执行输出分块（节流写入，供控制台实时展示） | `run_id`、`step_id`、`seq`、`chunk`、`at` |
| `step.completed` | 桩执行器返回回执 | `run_id`、`step_id`、`completed_at`、`receipt`（`status`、`elapsed_ms`、`simulated`；真实模式另有 `tool`、`exit_code`、`artifact_path`、`output_hash` 等） |
| `telemetry.imported` | 导入外部遥测警报 | `run_id`、`alert_id`、`step_id`（背景警报为空）、`observed_at`、`source`、`rule`、`message` |
| `telemetry.correlated` | 关联器完成或更新分类 | `run_id`、`step_id`、`alert_ids`、`classification`、`window`、`correlated_at` |
| `run.stopped` | Kill switch、额度耗尽、人工停止或服务停机 | `run_id`、`reason`、`stopped_at` |
| `toolbox.inventoried` | 真实模式运行创建后盘点工具环境 | `run_id`、`tools`（名称/路径/版本）、`missing`、`available_capabilities`、`provisionable_capabilities`、`checked_at` |
| `toolbox.provisioning` | 缺失工具开始自动安装 | `run_id`、`tool`、`method`、`pkg`、`started_at` |
| `toolbox.provisioned` | 缺失工具被自动安装 | `run_id`、`tool`、`method`、`pkg`、`prefix`、`path`、`provisioned_at` |
| `toolbox.cleaned` | 运行停止后删除临时工具前缀 | `run_id`、`prefix`、`removed_at` |

## 策略闸门

闸门按以下顺序评估，任一项不通过即拒绝；拒绝会写入 `step.rejected`：

1. **Kill switch / 上下文取消**：`kill_switch`（「Kill switch 已触发，拒绝执行步骤并终止运行」），终止运行。
2. **所有权验证**：`ownership_unverified`（「未完成目标所有权验证，拒绝执行步骤」）。
3. **目标格式与允许列表**：
   - 非法目标格式 → `invalid_target`（「目标格式无效，拒绝执行步骤」）。
   - 目标不在允许列表 → `target_not_allowed`（「目标不在授权允许列表内，拒绝执行步骤」）。
   - 允许列表支持精确域名、`*.example.com` 子域通配（仅匹配子域，不匹配根域，支持多级子域）与 CIDR 网段（解析真实 IP 后按包含关系匹配，不匹配裸 IP 条目）。
4. **UTC 授权时间窗**：`outside_time_window`（「当前 UTC 时间不在授权时间窗内，拒绝执行步骤」），半开区间 `[window_start, window_end)`。已批准步骤在执行前还会复核时间窗，过期则写入 `step.rejected`（原因仍为 `outside_time_window`）而不执行。
5. **单次运行总额度**：`quota_exhausted`（「已达到单次运行最大批准步骤额度，终止运行」），同时追加 `run.stopped`（`budget_exhausted`）并取消该运行上下文。
6. **每分钟速率**：`rate_limited`（「已达到每分钟批准步骤速率上限，拒绝执行步骤」），仅拒绝当前步骤，不终止运行；速率按最近 1 分钟滑动窗口统计。

额度耗尽与 Kill switch 会终止整个运行；其余策略拒绝只停止当前步骤，运行继续并可由规划子代理发起自适应复测。已停止的运行拒绝新提案，审批接口按停止原因写入 `step.rejected`，不再执行。

真实执行模式下，引擎在闸门批准之后、执行之前还会检查**能力危险类别**：`exploit` 类动作在 `exploitation.auto_confirm: false` 时以 `confirmation_required` 拒绝（「利用类步骤需要人工确认：未启用自动确认（exploitation.auto_confirm=false），拒绝执行」），拒绝同样触发自适应复测；`baseline` 与 `detect` 类不受此限制。

## 执行器与 HMAC 归因

第一版执行器为 `StubExecutor`：

- 不发起任何网络请求，只做输入校验、归因签名构造与自检，并返回确定性安全回执：`status` 固定为 `ok`、`simulated` 固定为 `true`、`elapsed_ms` 按动作固定为 `http_baseline=12`、`dns_baseline=4`、`tls_baseline=7`。
- 请求推导：`http_baseline` → `GET /`；`dns_baseline` → `DNS <target>`；`tls_baseline` → `TLS <target>`。
- 归因头（除运行 ID 与签名的必需头外，额外携带步骤 ID 与时间戳）：
  - `X-Pentest-Run-ID`
  - `X-Pentest-Signature`
  - `X-Pentest-Step-ID`
  - `X-Pentest-Timestamp`（UTC RFC3339Nano）
- 签名算法：以 `BAS_HMAC_SECRET` 为密钥的 HMAC-SHA256，对以下规范串计算并输出小写十六进制：

```text
<run_id>\n<step_id>\n<timestamp>\n<method>\n<path>\n<sha256(body) 十六进制>
```

其中 `body` 为空时为其空字节串的 SHA-256。密钥只存在于进程内存，不写入任何事件、配置、日志、错误或界面。

## 工具链生命周期（真实执行模式）

`executor.mode: real` 时，工具以完整生命周期管理，每一步都写入事件台账：

1. **盘点**（服务启动 + 运行创建）：`internal/toolbox` 按注册表扫描 PATH 与常见目录（`~/go/bin`、`/usr/local/bin`、`/opt/homebrew/bin` 等），用各工具的版本参数探测版本；运行创建后把快照写入 `toolbox.inventoried`。
2. **能力解析（自适应选型）**：规划器只提**能力**（如 `port_scan_tcp`），执行层按注册表候选优先级解析为具体工具：`rustscan` 缺失则回退 `nmap`，再缺失回退 `naabu`；需要 root 的工具在非 root 环境自动跳过。
3. **按需安装（可选）**：`executor.auto_provision: true` 时，缺失工具按配方白名单安装到运行级临时前缀 `<tool_prefix>/<run_id>/toolbin`（`go install` 用 `GOBIN` 指向前缀、`pip` 用独立 venv、`brew` 记录公式、GitHub Release 下载官方资产），并写入 `toolbox.provisioned`。禁止任意命令：每个安装配方都是固定参数列表的直接进程调用。
4. **执行**：参数由注册表模板展开（占位符 `{target}` `{wordlist}` `{artifact}` 与归因头 `{h_*}`），`exec.CommandContext` 直接调用（不经过 shell），进程组统一受超时/Kill switch 击杀，输出落盘 `data/artifacts/<run_id>/<step_id>.out` 并记录 SHA-256 哈希。
5. **清理**：运行停止（`run.stopped`）后删除该运行的临时前缀、`brew uninstall` 本次安装的公式，写入 `toolbox.cleaned`。服务停机时兜底清理所有残留前缀。**只清理自己安装的内容，绝不触碰系统原有包。**

内置注册表覆盖：`rustscan`/`nmap`/`naabu`（端口）、`httpx`/`whatweb`（Web 指纹）、`nuclei`（CVE 模板 + 漏洞类别标签：SSRF、IDOR/BOLA、LFI、SSTI、CORS、开放重定向、CRLF、XXE）、`nikto`/`wpscan`（Web 已知问题）、`ffuf`/`gobuster`/`dirb`（目录）、`sqlmap`（SQLi 检测）、`dalfox`/`kxss`（XSS）、`katana`/`gau`/`waybackurls`（爬行与历史 URL）、`subfinder`/`amass`/`dnsx`（子域名）、`tlsx`（TLS）、`wafw00f`（WAF）、`arjun`（参数）、`hydra`（凭据爆破，利用类）与 ctkqiang 自有工具 `qiankunquan`（端口 + 版本 + CVE 关联）、`vecmap`（向量库攻击面）、`pwncamera`（ONVIF/RTSP 摄像头）。

控制台从工具输出中自动解析「发现了什么」：端口扫描 → 开放端口清单；nuclei → 按严重级别计数（SSRF/IDOR/LFI/SSTI/CORS/重定向/CRLF/XXE 共用同一解析规则）；sqlmap → 注入判定；dalfox → POC 计数；ffuf → 发现路径数；子域名 → 枚举数量；httpx → 状态码；wafw00f/whatweb/TLS 各有规则。步骤卡片与页面顶部「本次扫描发现」汇总条直接展示结论（风险红 / 发现绿 / 结论蓝），实时执行面板在执行中显示当前能力（如「正在执行 nuclei（SSRF 检测）」）。

能力危险类别：`baseline`（侦察）与 `detect`（检测）经策略闸门即可执行；`exploit`（利用）默认以 `confirmation_required` 拒绝，仅在 `exploitation.auto_confirm: true` 时放行。利用类步骤的拒绝与普通拒绝一样触发自适应复测（规划器会改提其他能力）。

## 遥测关联规则

- 运行创建时确定的关联窗口为 `[completed_at, completed_at + window]`（闭区间，默认 2 分钟，可通过 `correlation.window` 配置）。
- 关联器对每个已完成的步骤检查该运行下 `step_id` 匹配的遥测警报，按 `observed_at` 是否落入闭区间计数：
  - 0 条 → `missed`（漏检）
  - 恰好 1 条 → `detected`（已检出）
  - 2 条及以上 → `noisy`（告警噪声）
- 每次分类变化都追加 `telemetry.correlated`；重复导入同一 `run_id + alert_id` 会返回「已存在」且不再追加事件。
- `step_id` 为空的遥测导入作为背景警报，只参与覆盖统计中的 `background_alerts`，不影响步骤分类。
- `findings` 投影只收录 `missed` 与 `noisy` 两类缺口，并附中文说明（「未检测到关联警报（检测缺口）」或「命中多条关联警报（告警噪声）」）；`coverage` 统计 `detected`、`missed`、`noisy`、`total` 与 `background_alerts`。

## 自适应复测与持续推进

- 当步骤被策略拒绝（因 `kill_switch`、`quota_exhausted`、`run_stopped` 终止、或 `outside_time_window` 时间窗过期——此时任何新提案都会被同样拒绝，不再触发无意义复测），或步骤完成但回执状态不为 `ok` 时，引擎会调度规划子代理生成修订提案。
- 执行器硬错误（如上下文失效、执行器内部失败）也会把步骤写入 `step.rejected`（原因码 `executor_error`）并进入复测链，绝不把步骤永远留在「已批准」状态。
- 修订提案必须更换基线类型（`action` 与失败步骤不同），并通过 `revises_step_id` 指向被修订步骤，形成可可视化的复测链条。
- 限制：单条修订链最大深度为 2；单次运行最多产生 4 条修订提案。
- **持续推进（续测）**：一批步骤全部结束（无论成功还是失败）且运行未停止、额度未耗尽时，引擎自动规划下一轮测试（防抖 400ms 合并同批次的多条完成事件）。单次错误绝不终止渗透测试：失败先走复测链，复测不可行（深度/次数上限）时直接进入下一轮。额度耗尽时由策略闸门按 `quota_exhausted` 正常终止运行。
- 规划子代理输入包含运行摘要、剩余额度、最近 10 条已拒绝或已完成步骤，以及可选的 `retest` 修订提示。首次规划输出 1 到 3 条提案，修订规划必须且只能输出 1 条。

## 规划子代理与严格 JSON 校验

- 模型提供方抽象为 `internal/llm.Provider`；生产实现为 DeepSeek OpenAI 兼容客户端，请求 `POST {base}/chat/completions`，启用 `response_format: {"type":"json_object"}`，`Authorization: Bearer <DEEPSEEK_API_KEY>` 仅进请求头。
- 输出必须通过严格 JSON Schema 校验：允许字段仅为 `proposals` 数组，每项仅允许 `action`、`target`、`rationale`、`expected_signals`，其中 `action` 的枚举由本次规划的「可用动作目录」动态生成（stub 模式为三种基线，real 模式为注册表全部能力）；校验器拒绝未知字段、重复字段、尾随内容、类型不符、枚举越界、长度或数量超限、嵌套过深等，并返回中文错误。
- 规划器提示词明确禁止脚本、命令、原始请求体、请求头、攻击载荷或任何漏洞利用内容，且目标只能是授权范围内的域名或 IP 字面量。

## gRPC 接口

定义位于 `proto/engine/v1/engine.proto`，服务名为 `engine.v1.Engine`：

- `ListRuns`、`CreateRun`、`GetRun`、`ListSteps`
- `ApproveStep`、`PlanRun`
- `ImportTelemetry`
- `TriggerKillSwitch`（必须显式传入 `confirmed=true`，指定 `run_id` 终止单个运行，留空终止全部活跃运行并激活全局 Kill switch）
- `StreamEvents`（服务端流，可按 `run_id` 过滤）
- `GetTimeline`、`GetFindings`、`GetCoverage`、`GetStatus`

错误统一映射为 gRPC 状态码并附带中文消息：运行/步骤不存在为 `NotFound`，已终止运行或 Kill switch 拒绝为新请求为 `FailedPrecondition`，参数校验失败为 `InvalidArgument`，事件流版本冲突为 `Aborted`，超时为 `DeadlineExceeded`，取消为 `Canceled`。

## HTTP API 与 SSE

Gin 控制面仅监听回环地址（默认 `127.0.0.1:8080`），由 `serve` 通过内部 gRPC 客户端调用核心引擎。所有接口使用统一中文 JSON 信封：

- 成功：`{"ok":true,"message":"中文提示","data":...}`
- 失败：`{"ok":false,"code":"错误码","message":"中文错误"}`

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/v1/status` | 服务状态、Kill switch 状态、活跃运行数、引擎版本 |
| `GET /api/v1/runs` | 运行列表 |
| `POST /api/v1/runs` | 创建授权运行 |
| `GET /api/v1/runs/{id}` | 运行详情 |
| `GET /api/v1/runs/{id}/steps` | 运行下步骤、闸门判定、回执与关联结果 |
| `POST /api/v1/runs/{id}/steps/{step_id}/approve` | 触发或重放步骤审批 |
| `POST /api/v1/runs/{id}/plan` | 手动触发规划子代理 |
| `POST /api/v1/runs/{id}/restart` | 重新运行已停止的运行：按原授权范围创建新运行，请求体可选择性覆盖 `window_start`/`window_end`；进行中返回 409 `run_not_stopped` |
| `POST /api/v1/telemetry` | 导入遥测警报 |
| `POST /api/v1/kill-switch` | 触发 Kill switch（`{"run_id":"...","confirmed":true}`，`run_id` 留空表示全局） |
| `GET /api/v1/events` | SSE 实时事件流，支持 `run_id` 查询参数过滤；先发送 `event: ready`，随后推送 `event: engine-event`，每 15 秒发送心跳 |
| `GET /api/v1/projections/{timeline\|findings\|coverage}` | 投影数据，支持 `run_id` 查询参数 |

错误映射：`InvalidArgument` → 400 `invalid_argument`，`NotFound` → 404 `not_found`，`FailedPrecondition` / `Aborted` → 409，`Unavailable` → 503，`DeadlineExceeded` → 504，`Canceled` → 499。请求体限制为 2 MiB。未匹配的 `/api/` 路径返回 404 中文 JSON；其余路径服务内嵌前端产物，前端路由回退到 `index.html`；`assets/` 下带内容哈希的静态资源返回一年 `immutable` 缓存头，入口页返回 `no-cache`。

## 管理界面

Vue 3 单页应用（`web/`）构建产物通过 `//go:embed all:dist` 内嵌进 Go 二进制，不依赖任何外部 CDN 或在线字体。界面采用墨黑、朱红与金色的原创中文视觉体系，分类色板为 detected `#199e70`、missed `#3987e5`、noisy `#d95926`。

启动 `serve` 后访问 `http://127.0.0.1:8080`：

- `/` 仪表盘（总览）：紧凑行动条（新建授权运行入口）+ **实时执行状态面板**（当前正在运行的工具、参数与实时输出，缺失工具自动安装进度）+ **最近扫描发现**（各运行解析出的风险与发现，点击直达步骤）+ 运行列表（含「时间窗已过期」徽章）；遥测覆盖与事件流收在可折叠区内。
- `/runs/:id` 运行详情：**实时执行状态面板**（工具名、能力、目标、参数摘要、耗时计时与终端风格实时输出流；执行完成后保留「最近执行」摘要）、问题横幅（规划失败 / 时间窗过期 / 未验证所有权 / 已终止，均带处置入口）、执行步骤列表（每步卡片直接显示「发现了什么」，含自适应复测链条与步骤抽屉完整输出）、审计日志收在可折叠区内；运行终止后提供**「重新运行」**按钮，弹窗内可选新时间窗。工具可用性不单独展示：缺失工具在步骤需要时自动安装（实时面板显示安装进度），安装失败/工具不可用时以中文原因显示在步骤结果中。
- `/findings` 发现：**真实扫描结论汇总**（风险红 / 发现绿 / 结论蓝，来自工具输出解析，点击直达对应步骤），按严重程度与运行筛选；检测覆盖缺口（漏检与告警噪声）收在可折叠区内。
- `/coverage` 覆盖统计：`detected`、`missed`、`noisy` 计数、背景警报与占比条。
- `/control` 终止控制：全局或按运行触发 Kill switch、终止确认弹窗、运行状态展示。

界面通过 SSE 接收实时领域事件：`step.executing` 点亮执行状态面板，`step.output` 分块滚动展示工具输出，`toolbox.provisioning/provisioned/cleaned` 驱动安装进度与台账，Kill switch 触发后显示已终止状态。

### 界面截图

以下截图取自一次完整的本地验收会话（SQLite 事件库、`http://127.0.0.1:18080` 控制台、`DEEPSEEK_BASE_URL` 指向本地 OpenAI 兼容 mock 服务，未使用真实 DeepSeek 密钥对外请求），文件位于 `docs/screenshots/`：

#### 指挥台总览与运行追踪

<table>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/screenshots/01-dashboard.png">
        <img src="docs/screenshots/01-dashboard.png" alt="01-dashboard.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/01-dashboard.png">01-dashboard.png</a></strong>
      <br />
      <sub>仪表盘总览：进行中运行、已批准/检测缺口/告警噪声统计、授权运行列表、遥测覆盖总览与最新检测缺口</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/screenshots/02-run-detail-retest-chain.png">
        <img src="docs/screenshots/02-run-detail-retest-chain.png" alt="02-run-detail-retest-chain.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/02-run-detail-retest-chain.png">02-run-detail-retest-chain.png</a></strong>
      <br />
      <sub>运行详情与自适应复测链条：越界步骤被拒绝后触发不同基线动作修订，链条最深 2 层</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/screenshots/03-run-detail-timeline-ledger.png">
        <img src="docs/screenshots/03-run-detail-timeline-ledger.png" alt="03-run-detail-timeline-ledger.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/03-run-detail-timeline-ledger.png">03-run-detail-timeline-ledger.png</a></strong>
      <br />
      <sub>运行时间线与步骤台账：按流版本排序的事件日志、闸门判定、桩回执与关联分类</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/screenshots/04-step-drawer.png">
        <img src="docs/screenshots/04-step-drawer.png" alt="04-step-drawer.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/04-step-drawer.png">04-step-drawer.png</a></strong>
      <br />
      <sub>步骤抽屉：提案字段、策略闸门判定、安全桩回执与遥测关联结果</sub>
    </td>
  </tr>
</table>

#### 检测缺口与遥测覆盖

<table>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/screenshots/05-findings.png">
        <img src="docs/screenshots/05-findings.png" alt="05-findings.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/05-findings.png">05-findings.png</a></strong>
      <br />
      <sub>检测缺口：<code>missed</code> 漏检与 <code>noisy</code> 告警噪声发现列表</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/screenshots/06-coverage.png">
        <img src="docs/screenshots/06-coverage.png" alt="06-coverage.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/06-coverage.png">06-coverage.png</a></strong>
      <br />
      <sub>遥测覆盖：三类关联分布、背景警报与各运行覆盖明细</sub>
    </td>
  </tr>
</table>

#### Kill Switch 终止控制与已终止状态

<table>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/screenshots/07-control-kill-switch-standby.png">
        <img src="docs/screenshots/07-control-kill-switch-standby.png" alt="07-control-kill-switch-standby.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/07-control-kill-switch-standby.png">07-control-kill-switch-standby.png</a></strong>
      <br />
      <sub>终止控制：Kill switch 待命状态与运行状态列表</sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/screenshots/08-kill-switch-confirm-modal.png">
        <img src="docs/screenshots/08-kill-switch-confirm-modal.png" alt="08-kill-switch-confirm-modal.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/08-kill-switch-confirm-modal.png">08-kill-switch-confirm-modal.png</a></strong>
      <br />
      <sub>全局 Kill switch 确认弹窗：需勾选确认后按钮才可用</sub>
    </td>
  </tr>
  <tr>
    <td width="50%" valign="top">
      <a href="docs/screenshots/09-control-kill-switch-triggered.png">
        <img src="docs/screenshots/09-control-kill-switch-triggered.png" alt="09-control-kill-switch-triggered.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/09-control-kill-switch-triggered.png">09-control-kill-switch-triggered.png</a></strong>
      <br />
      <sub>Kill switch 已触发：全部运行已终止、活跃运行 0 个、实时事件脉搏显示 <code>run.stopped(kill_switch)</code></sub>
    </td>
    <td width="50%" valign="top">
      <a href="docs/screenshots/10-dashboard-after-kill.png">
        <img src="docs/screenshots/10-dashboard-after-kill.png" alt="10-dashboard-after-kill.png" width="100%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/10-dashboard-after-kill.png">10-dashboard-after-kill.png</a></strong>
      <br />
      <sub>Kill switch 触发后的仪表盘：冻结提示、新建授权运行按钮禁用与所有运行已终止</sub>
    </td>
  </tr>
  <tr>
    <td colspan="2" align="center" valign="top">
      <a href="docs/screenshots/11-run-detail-stopped.png">
        <img src="docs/screenshots/11-run-detail-stopped.png" alt="11-run-detail-stopped.png" width="75%" />
      </a>
      <br />
      <strong><a href="docs/screenshots/11-run-detail-stopped.png">11-run-detail-stopped.png</a></strong>
      <br />
      <sub>已终止运行详情：终止横幅、失效关闭提示与已保留的历史步骤/关联结果</sub>
    </td>
  </tr>
</table>

### 重新构建前端

仓库已包含构建产物 `web/dist`，无需 Node.js 即可直接 `go build`。如需修改前端：

```bash
cd web
npm ci
npm run build
```

`npm run build` 会执行 `vite build`，随后由 `postbuild` 脚本 `node scripts/clean-dist.mjs` 清理产物中的注释标记。构建完成后回到仓库根目录重新编译 Go 程序即可内嵌最新产物。

## 测试与验收

测试以表驱动单元测试与集成测试为主（Go 测试函数名保留英文，子测试用例与失败消息使用中文），覆盖：

- 事件存储：乐观并发冲突、版本连续校验、批量校验、持久化与流隔离（内存与 SQLite）。
- 策略闸门：时间窗过期、目标越界、缺少所有权验证、额度耗尽、速率限制、非法目标与自定义速率窗口。
- 允许列表：精确域名、通配子域、CIDR 真实 IP 包含、规范化与非法条目。
- 投影：确定性重放、重复投递幂等、findings 仅含 missed/noisy、coverage 统计与背景警报。
- LLM：严格 JSON Schema 拒绝未知字段、重复字段、尾随内容、类型/枚举/长度/数量/深度错误；DeepSeek 客户端请求头与响应解析（全部使用本地 mock 服务，不发起外部请求）。
- 执行器：HMAC 签名与篡改检测、桩执行器确定性回执与上下文取消。
- 规划器：自适应复测、模拟 Provider、非法输出拒绝。
- 关联器：窗口边界、0/1/多警报分类与幂等比较。
- 应用服务与核心引擎：全链路（规划 → 闸门 → 桩回执 → 关联 → 投影）、策略拒绝仅停当前步骤、额度耗尽终止、速率限制、复测链深度与次数上限、Kill switch 按运行与全局、在途执行取消、历史重放与手动触发规划。
- 总线、配置与 HTTP 集成：慢消费者不阻塞、载荷隔离、配置校验、Gin REST 信封与错误映射、SSE 事件流过滤、内嵌静态资源与缓存头。

运行以下命令进行验证：

```bash
go build ./...
go vet ./...
go test -race ./...
```

端到端验收建议：

1. 清空或移除必需环境变量后执行 `go run ./cmd/engine serve`，确认中文拒绝信息与非零退出。
2. 配置必需环境变量与本地 SQLite 启动 `serve`，浏览器访问 `http://127.0.0.1:8080`。
3. 在界面或通过 CLI 创建授权运行，观察规划子代理生成检测提案（真实模式含端口扫描、指纹、CVE/SSRF/IDOR 检测等），自动经过策略闸门并真实执行：实时执行状态面板显示正在运行的工具与输出流，步骤卡片与「本次扫描发现」汇总条直接显示结论。
4. 导入遥测警报（对某步骤 1 条、另一缺失步骤 0 条、另一多报步骤多条），确认出现 `detected`、`missed`、`noisy` 并在发现与覆盖页面展示。
5. 执行 `go run ./cmd/replay --compare http://127.0.0.1:8080 <run_id>`，确认输出「比对通过」。
6. 在控制页面或 CLI 触发 Kill switch，确认运行状态变为已终止、不再批准新步骤、在途执行被取消，且界面显示已终止。
7. 验证自适应复测时，可使用 `DEEPSEEK_BASE_URL` 指向本地兼容 mock 服务（默认仍为官方地址），禁止用真实密钥向外部服务发送测试流量。

### 验收结果摘要

以下为 2026-12-26 在本地一次完整验收的真实输出摘要（SQLite 事件库；`DEEPSEEK_BASE_URL` 指向本地 OpenAI 兼容 mock 服务，占位密钥仅通过环境变量注入，未使用真实 DeepSeek 密钥，也未向外部服务发送模型请求）：

- `gofmt -l cmd internal web`：无输出。
- `go build ./...`：退出码 0。
- `go vet ./...`：退出码 0，无告警。
- `go test -race -count=1 ./...`：退出码 0；`cmd/engine`、`internal/agents/correlator`、`internal/agents/planner`、`internal/app`、`internal/bus`、`internal/config`、`internal/eventstore`、`internal/httpapi`、`internal/llm`、`internal/policy`、`internal/projections`、`internal/runners` 共 12 个包全部 `ok`（`cmd/replay`、`internal/domain`、`internal/grpcapi`、`internal/grpcapi/pb`、`web` 无测试文件）。
- 缺少必需环境变量时 `go run ./cmd/engine serve` 输出「错误：启动被拒绝：缺少必需环境变量 DEEPSEEK_API_KEY」并以状态码 1 退出。
- `go run ./cmd/replay --config ... --compare http://127.0.0.1:18080 <run_id>` 输出「比对通过：重放结果与在线投影完全一致（timeline、findings、coverage）」；实测运行含 `run.stopped(kill_switch)` 共 21 条事件、3 个已关联步骤与 1 条背景警报。
- 全链路：创建授权运行后，规划子代理经 mock Provider 提出 `http_baseline`、`dns_baseline`、`tls_baseline` 三类步骤并通过策略闸门执行安全桩；越界、过期、超额度提案分别以 `target_not_allowed`、`outside_time_window`、`quota_exhausted` 拒绝（越界与过期仅停当前步骤并触发自适应复测，运行保持活跃；额度耗尽终止运行并写入 `run.stopped(budget_exhausted)`）；遥测导入 0/1/2 条分别得到 `missed`/`detected`/`noisy`，重复导入返回「警报已存在，忽略重复导入」。
- Kill switch：按运行终止后该运行不再接受规划（409「运行已终止，无法继续操作」），在途执行取消；全局终止后新建运行返回 409「Kill switch 已触发，拒绝创建新运行」；在控制台页面通过确认弹窗触发全局 Kill switch 后，顶栏、侧栏与页面显示已触发/已终止，全部运行状态变为已终止。

## 生产就绪状态

2026-12-27 审计与修复后验证矩阵（全部通过 `go test -race ./...` 与实机 e2e）：

| 能力 | 状态 | 验证方式 |
| --- | --- | --- |
| 事件溯源 + 乐观并发 | ✅ | 单测（版本冲突、流隔离、批量校验）+ 重放比对 |
| 全局 Kill switch 崩溃持久化 | ✅ | e2e：触发 → SIGKILL 引擎 → 重启 → 状态仍为已触发、拒绝新运行 |
| 崩溃重启孤儿步骤恢复 | ✅ | e2e：执行中强杀引擎 → 重启 → 步骤以 `engine_restart` 作废并进入时间线 |
| 规划器失败可见性 | ✅ | `planner.failed` 事件入账，运行页横幅 + 实时 toast，提示检查密钥/连通性 |
| 超时与取消（进程组击杀） | ✅ | 单测（超时、上下文取消）+ 实施进程组 SIGKILL |
| 工具自动安装/清理 | ✅ | 单测 + e2e（安装→执行→运行结束删除临时前缀） |
| 输出落盘 + SHA-256 回执 | ✅ | e2e（产物文件、哈希、字节数入账） |
| 界面浏览器级验证 | ✅ | Playwright 渲染（执行中状态、结果摘要、仪表盘） |
| 密钥不落盘不入日志 | ✅ | 密钥仅存进程内存；启动信息、日志、事件均不含密钥 |

已知限制（部署前必须了解）：

- **无鉴权、仅回环监听**：面向单机私有部署；如需远程访问，必须置于带鉴权的反向代理之后。
- **引擎被 SIGKILL 时子工具进程可能残留**：正常关闭/Kill switch/超时都会按进程组击杀；仅 `kill -9` 引擎进程时子进程无法感知父进程死亡（macOS 无 PDEATHSIG）。崩溃后重启会自动作废未完成步骤，但残留的工具进程需人工确认（`ps` 查看后清理）。
- **产物与事件库无自动轮转**：`data/artifacts` 与 SQLite 会随使用增长；定期备份（复制 `data/bas.db`）与清理产物目录即可。
- 未提供多用户/审计权限模型；审计靠事件台账本身。

## 已知限制

- 默认执行模式（`stub`）仅为安全桩，不执行任何真实网络探测；真实工具编排需显式开启 `executor.mode: real`。
- 真实模式只做检测，不生成利用载荷、不执行 exploit；利用类动作默认拒绝，需显式开启 `exploitation.auto_confirm` 且仍受闸门约束。
- 真实执行器的参数由注册表模板展开，不支持自由参数或任意命令；需要自由参数的工具不在自动编排范围内。
- 仅监听回环地址且无鉴权，不应暴露到不可信网络。
- 不提供离线演示模式或自动降级；`serve` 缺少必需环境变量时拒绝启动。
- PostgreSQL 驱动已实现，使用前需自行提供可用实例与连接串并执行 `migrations/postgres/001_events.sql`；默认配置与端到端验证使用 SQLite。
