package domain

import "time"

const (
	EventEngagementScopeVerified = "engagement.scope_verified"
	EventRunCreated              = "run.created"
	EventStepProposed            = "step.proposed"
	EventStepApproved            = "step.approved"
	EventStepRejected            = "step.rejected"
	EventStepExecuting           = "step.executing"
	EventStepOutput              = "step.output"
	EventStepCompleted           = "step.completed"
	EventTelemetryImported       = "telemetry.imported"
	EventTelemetryCorrelated     = "telemetry.correlated"
	EventRunStopped              = "run.stopped"
	EventToolboxInventoried      = "toolbox.inventoried"
	EventToolboxProvisioning     = "toolbox.provisioning"
	EventToolboxProvisioned      = "toolbox.provisioned"
	EventToolboxCleaned          = "toolbox.cleaned"
	EventPlannerFailed           = "planner.failed"
	EventSystemKillSwitch        = "system.kill_switch_engaged"
)

const (
	ActionHTTPBaseline = "http_baseline"
	ActionDNSBaseline  = "dns_baseline"
	ActionTLSBaseline  = "tls_baseline"
)

const (
	StepStatusProposed  = "proposed"
	StepStatusApproved  = "approved"
	StepStatusRejected  = "rejected"
	StepStatusCompleted = "completed"
)

const (
	ClassificationDetected = "detected"
	ClassificationMissed   = "missed"
	ClassificationNoisy    = "noisy"
)

const (
	ReasonKillSwitch           = "kill_switch"
	ReasonOwnershipUnverified  = "ownership_unverified"
	ReasonTargetNotAllowed     = "target_not_allowed"
	ReasonInvalidTarget        = "invalid_target"
	ReasonOutsideTimeWindow    = "outside_time_window"
	ReasonQuotaExhausted       = "quota_exhausted"
	ReasonRateLimited          = "rate_limited"
	ReasonRunStopped           = "run_stopped"
	ReasonConfirmationRequired = "confirmation_required"
	ReasonEngineRestart        = "engine_restart"
	ReasonExecutorError        = "executor_error"
)

const (
	StopReasonKillSwitch      = "kill_switch"
	StopReasonBudgetExhausted = "budget_exhausted"
	StopReasonManual          = "manual"
	StopReasonShutdown        = "shutdown"
)

const (
	StreamEngagementPrefix = "engagement:"
	StreamRunPrefix        = "run:"
	StreamSystemPrefix     = "system:"
)

type Window struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type ScopeSnapshot struct {
	EngagementID      string    `json:"engagement_id"`
	Allowlist         []string  `json:"allowlist"`
	Window            Window    `json:"window"`
	OwnershipVerified bool      `json:"ownership_verified"`
	MaxSteps          int       `json:"max_steps"`
	MaxStepsPerMinute int       `json:"max_steps_per_minute"`
	VerifiedAt        time.Time `json:"verified_at"`
}

type EngagementScopeVerified struct {
	EngagementID      string    `json:"engagement_id"`
	Allowlist         []string  `json:"allowlist"`
	Window            Window    `json:"window"`
	OwnershipVerified bool      `json:"ownership_verified"`
	MaxSteps          int       `json:"max_steps"`
	MaxStepsPerMinute int       `json:"max_steps_per_minute"`
	VerifiedAt        time.Time `json:"verified_at"`
}

type RunCreated struct {
	RunID        string        `json:"run_id"`
	EngagementID string        `json:"engagement_id"`
	Scope        ScopeSnapshot `json:"scope"`
	CreatedAt    time.Time     `json:"created_at"`
}

type StepProposed struct {
	RunID           string    `json:"run_id"`
	StepID          string    `json:"step_id"`
	ProposalID      string    `json:"proposal_id"`
	Agent           string    `json:"agent"`
	Action          string    `json:"action"`
	Target          string    `json:"target"`
	Rationale       string    `json:"rationale"`
	ExpectedSignals []string  `json:"expected_signals"`
	ProposedAt      time.Time `json:"proposed_at"`
	RevisesStepID   string    `json:"revises_step_id,omitempty"`
}

type GateSummary struct {
	Result              string    `json:"result"`
	ApprovedCount       int       `json:"approved_count"`
	MaxSteps            int       `json:"max_steps"`
	ApprovalsLastMinute int       `json:"approvals_last_minute"`
	MaxStepsPerMinute   int       `json:"max_steps_per_minute"`
	CheckedAt           time.Time `json:"checked_at"`
}

type StepApproved struct {
	RunID      string      `json:"run_id"`
	StepID     string      `json:"step_id"`
	ApprovedAt time.Time   `json:"approved_at"`
	Gate       GateSummary `json:"gate"`
}

type StepRejected struct {
	RunID      string    `json:"run_id"`
	StepID     string    `json:"step_id"`
	ProposalID string    `json:"proposal_id"`
	ReasonCode string    `json:"reason_code"`
	ReasonZh   string    `json:"reason_zh"`
	RejectedAt time.Time `json:"rejected_at"`
}

// StepExecuting 记录步骤开始真实执行（工具、参数摘要与开始时间）。
type StepExecuting struct {
	RunID      string    `json:"run_id"`
	StepID     string    `json:"step_id"`
	Tool       string    `json:"tool"`
	Capability string    `json:"capability"`
	Target     string    `json:"target"`
	Argv       []string  `json:"argv"`
	StartedAt  time.Time `json:"started_at"`
}

// StepOutput 记录执行过程中的输出分块（节流后写入，供控制台实时展示）。
type StepOutput struct {
	RunID  string    `json:"run_id"`
	StepID string    `json:"step_id"`
	Seq    int       `json:"seq"`
	Chunk  string    `json:"chunk"`
	At     time.Time `json:"at"`
}

type Receipt struct {
	Status    string `json:"status"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Simulated bool   `json:"simulated"`
	// 以下字段仅真实执行器写入（Simulated=false）。
	Tool            string `json:"tool,omitempty"`             // 实际执行的工具规范名
	Capability      string `json:"capability,omitempty"`       // 步骤能力
	ExitCode        int    `json:"exit_code"`                  // 工具退出码（未启动为 -1）
	ArtifactPath    string `json:"artifact_path,omitempty"`    // 输出落盘路径
	OutputHash      string `json:"output_hash,omitempty"`      // 输出 SHA-256（十六进制）
	OutputBytes     int64  `json:"output_bytes,omitempty"`     // 输出字节数
	Provisioned     bool   `json:"provisioned,omitempty"`      // 本次执行前是否自动安装了工具
	ProvisionMethod string `json:"provision_method,omitempty"` // 自动安装方法（go/pip/brew/github_release）
	ErrorZh         string `json:"error_zh,omitempty"`         // 失败原因（中文）
}

type StepCompleted struct {
	RunID       string    `json:"run_id"`
	StepID      string    `json:"step_id"`
	CompletedAt time.Time `json:"completed_at"`
	Receipt     Receipt   `json:"receipt"`
}

type TelemetryImported struct {
	RunID      string    `json:"run_id"`
	AlertID    string    `json:"alert_id"`
	StepID     string    `json:"step_id,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
	Source     string    `json:"source"`
	Rule       string    `json:"rule"`
	Message    string    `json:"message"`
}

type TelemetryCorrelated struct {
	RunID          string    `json:"run_id"`
	StepID         string    `json:"step_id"`
	AlertIDs       []string  `json:"alert_ids"`
	Classification string    `json:"classification"`
	Window         Window    `json:"window"`
	CorrelatedAt   time.Time `json:"correlated_at"`
}

type RunStopped struct {
	RunID     string    `json:"run_id"`
	Reason    string    `json:"reason"`
	StoppedAt time.Time `json:"stopped_at"`
}

// ToolboxTool 是工具盘点中的单个工具快照。
type ToolboxTool struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
}

// ToolboxInventoried 记录一次运行的工具环境盘点结果。
type ToolboxInventoried struct {
	RunID         string        `json:"run_id"`
	Tools         []ToolboxTool `json:"tools"`
	Missing       []string      `json:"missing"`
	Available     []string      `json:"available_capabilities"`
	Provisionable []string      `json:"provisionable_capabilities"`
	CheckedAt     time.Time     `json:"checked_at"`
}

// ToolboxProvisioning 记录一次自动安装的开始（供控制台展示安装进度）。
type ToolboxProvisioning struct {
	RunID     string    `json:"run_id"`
	Tool      string    `json:"tool"`
	Method    string    `json:"method"`
	Pkg       string    `json:"pkg,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

// ToolboxProvisioned 记录一次自动安装。
type ToolboxProvisioned struct {
	RunID         string    `json:"run_id"`
	Tool          string    `json:"tool"`
	Method        string    `json:"method"`
	Pkg           string    `json:"pkg,omitempty"`
	Prefix        string    `json:"prefix"`
	Path          string    `json:"path"`
	ProvisionedAt time.Time `json:"provisioned_at"`
}

// ToolboxCleaned 记录临时工具前缀的清理。
type ToolboxCleaned struct {
	RunID     string    `json:"run_id"`
	Prefix    string    `json:"prefix"`
	RemovedAt time.Time `json:"removed_at"`
}

// PlannerFailed 记录一次规划子代理调用失败（供控制台展示与审计）。
type PlannerFailed struct {
	RunID   string    `json:"run_id"`
	ErrorZh string    `json:"error_zh"`
	At      time.Time `json:"at"`
}

// SystemKillSwitch 记录全局 Kill switch 的触发（写入专用系统流，重启后仍生效）。
type SystemKillSwitch struct {
	EngagedAt time.Time `json:"engaged_at"`
}
