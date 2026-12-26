package domain

import "time"

const (
	EventEngagementScopeVerified = "engagement.scope_verified"
	EventRunCreated              = "run.created"
	EventStepProposed            = "step.proposed"
	EventStepApproved            = "step.approved"
	EventStepRejected            = "step.rejected"
	EventStepCompleted           = "step.completed"
	EventTelemetryImported       = "telemetry.imported"
	EventTelemetryCorrelated     = "telemetry.correlated"
	EventRunStopped              = "run.stopped"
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
	ReasonKillSwitch          = "kill_switch"
	ReasonOwnershipUnverified = "ownership_unverified"
	ReasonTargetNotAllowed    = "target_not_allowed"
	ReasonInvalidTarget       = "invalid_target"
	ReasonOutsideTimeWindow   = "outside_time_window"
	ReasonQuotaExhausted      = "quota_exhausted"
	ReasonRateLimited         = "rate_limited"
	ReasonRunStopped          = "run_stopped"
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

type Receipt struct {
	Status    string `json:"status"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Simulated bool   `json:"simulated"`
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
