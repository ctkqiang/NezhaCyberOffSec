package domain

import (
	"encoding/json"
	"fmt"
	"time"

	"nezha_cyber_offsec/internal/eventstore"
)

type TelemetryAlert struct {
	AlertID    string
	StepID     string
	ObservedAt time.Time
	Source     string
	Rule       string
	Message    string
}

type Correlation struct {
	AlertIDs       []string
	Classification string
	Window         Window
	CorrelatedAt   time.Time
}

type Step struct {
	StepID          string
	ProposalID      string
	Agent           string
	Action          string
	Target          string
	Rationale       string
	ExpectedSignals []string
	ProposedAt      time.Time
	RevisesStepID   string
	Status          string
	ApprovedAt      time.Time
	Gate            GateSummary
	RejectedAt      time.Time
	ReasonCode      string
	ReasonZh        string
	CompletedAt     time.Time
	Receipt         *Receipt
	Correlation     *Correlation
	Executing       *StepExecution
}

// StepExecution 是步骤真实执行的开始信息与实时输出分块。
type StepExecution struct {
	Tool         string
	Capability   string
	Target       string
	Argv         []string
	StartedAt    time.Time
	OutputChunks []StepOutputChunk
}

// StepOutputChunk 是执行输出的一条分块。
type StepOutputChunk struct {
	Seq   int
	Chunk string
	At    time.Time
}

type Run struct {
	ID           string
	EngagementID string
	Scope        ScopeSnapshot
	CreatedAt    time.Time
	Steps        map[string]*Step
	StepOrder    []string
	Approvals    []time.Time
	Alerts       map[string]TelemetryAlert
	AlertOrder   []string
	Stopped      bool
	StopReason   string
	StoppedAt    time.Time
	Toolbox      *RunToolbox
	PlannerFails []PlannerFailed
}

// RunToolbox 是一次运行的工具环境快照与安装/清理台账。
type RunToolbox struct {
	Tools         []ToolboxTool
	Missing       []string
	Available     []string
	Provisionable []string
	CheckedAt     time.Time
	Provisioning  []ToolboxProvisioning
	Provisions    []ToolboxProvisioned
	Cleaned       bool
	CleanedAt     time.Time
}

func NewRun() *Run {
	return &Run{
		Steps:  make(map[string]*Step),
		Alerts: make(map[string]TelemetryAlert),
	}
}

func toUTC(t time.Time) time.Time {
	return t.UTC()
}

func unmarshalPayload[T any](ev eventstore.Event) (T, error) {
	var out T
	if err := json.Unmarshal(ev.Payload, &out); err != nil {
		return out, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
	}
	return out, nil
}

func (r *Run) ApprovedCount() int {
	return len(r.Approvals)
}

func (r *Run) Apply(ev eventstore.Event) error {
	switch ev.Type {
	case EventRunCreated:
		payload, err := unmarshalPayload[RunCreated](ev)
		if err != nil {
			return err
		}
		r.ID = payload.RunID
		r.EngagementID = payload.EngagementID
		scope := payload.Scope
		scope.Allowlist = append([]string(nil), scope.Allowlist...)
		scope.Window = Window{Start: toUTC(scope.Window.Start), End: toUTC(scope.Window.End)}
		scope.VerifiedAt = toUTC(scope.VerifiedAt)
		r.Scope = scope
		r.CreatedAt = toUTC(payload.CreatedAt)
	case EventStepProposed:
		payload, err := unmarshalPayload[StepProposed](ev)
		if err != nil {
			return err
		}
		if _, exists := r.Steps[payload.StepID]; exists {
			return fmt.Errorf("重复的步骤标识：%s", payload.StepID)
		}
		step := &Step{
			StepID:          payload.StepID,
			ProposalID:      payload.ProposalID,
			Agent:           payload.Agent,
			Action:          payload.Action,
			Target:          payload.Target,
			Rationale:       payload.Rationale,
			ExpectedSignals: append([]string(nil), payload.ExpectedSignals...),
			ProposedAt:      toUTC(payload.ProposedAt),
			RevisesStepID:   payload.RevisesStepID,
			Status:          StepStatusProposed,
		}
		r.Steps[payload.StepID] = step
		r.StepOrder = append(r.StepOrder, payload.StepID)
	case EventStepApproved:
		payload, err := unmarshalPayload[StepApproved](ev)
		if err != nil {
			return err
		}
		step, ok := r.Steps[payload.StepID]
		if !ok {
			return fmt.Errorf("步骤不存在：%s", payload.StepID)
		}
		approvedAt := toUTC(payload.ApprovedAt)
		gate := payload.Gate
		gate.CheckedAt = toUTC(gate.CheckedAt)
		step.Status = StepStatusApproved
		step.ApprovedAt = approvedAt
		step.Gate = gate
		r.Approvals = append(r.Approvals, approvedAt)
	case EventStepRejected:
		payload, err := unmarshalPayload[StepRejected](ev)
		if err != nil {
			return err
		}
		step, ok := r.Steps[payload.StepID]
		if !ok {
			return fmt.Errorf("步骤不存在：%s", payload.StepID)
		}
		step.Status = StepStatusRejected
		step.RejectedAt = toUTC(payload.RejectedAt)
		step.ReasonCode = payload.ReasonCode
		step.ReasonZh = payload.ReasonZh
		if payload.ProposalID != "" {
			step.ProposalID = payload.ProposalID
		}
	case EventStepExecuting:
		payload, err := unmarshalPayload[StepExecuting](ev)
		if err != nil {
			return err
		}
		step, ok := r.Steps[payload.StepID]
		if !ok {
			return fmt.Errorf("步骤不存在：%s", payload.StepID)
		}
		if step.Executing != nil {
			return fmt.Errorf("步骤重复开始执行：%s", payload.StepID)
		}
		step.Executing = &StepExecution{
			Tool:       payload.Tool,
			Capability: payload.Capability,
			Target:     payload.Target,
			Argv:       append([]string(nil), payload.Argv...),
			StartedAt:  toUTC(payload.StartedAt),
		}
	case EventStepOutput:
		payload, err := unmarshalPayload[StepOutput](ev)
		if err != nil {
			return err
		}
		step, ok := r.Steps[payload.StepID]
		if !ok {
			return fmt.Errorf("步骤不存在：%s", payload.StepID)
		}
		if step.Executing == nil {
			return fmt.Errorf("步骤尚未开始执行：%s", payload.StepID)
		}
		step.Executing.OutputChunks = append(step.Executing.OutputChunks, StepOutputChunk{
			Seq:   payload.Seq,
			Chunk: payload.Chunk,
			At:    toUTC(payload.At),
		})
	case EventStepCompleted:
		payload, err := unmarshalPayload[StepCompleted](ev)
		if err != nil {
			return err
		}
		step, ok := r.Steps[payload.StepID]
		if !ok {
			return fmt.Errorf("步骤不存在：%s", payload.StepID)
		}
		receipt := payload.Receipt
		step.Status = StepStatusCompleted
		step.CompletedAt = toUTC(payload.CompletedAt)
		step.Receipt = &receipt
	case EventTelemetryImported:
		payload, err := unmarshalPayload[TelemetryImported](ev)
		if err != nil {
			return err
		}
		alert := TelemetryAlert{
			AlertID:    payload.AlertID,
			StepID:     payload.StepID,
			ObservedAt: toUTC(payload.ObservedAt),
			Source:     payload.Source,
			Rule:       payload.Rule,
			Message:    payload.Message,
		}
		if _, exists := r.Alerts[alert.AlertID]; !exists {
			r.AlertOrder = append(r.AlertOrder, alert.AlertID)
		}
		r.Alerts[alert.AlertID] = alert
	case EventTelemetryCorrelated:
		payload, err := unmarshalPayload[TelemetryCorrelated](ev)
		if err != nil {
			return err
		}
		step, ok := r.Steps[payload.StepID]
		if !ok {
			return fmt.Errorf("步骤不存在：%s", payload.StepID)
		}
		alertIDs := append([]string(nil), payload.AlertIDs...)
		if alertIDs == nil {
			alertIDs = []string{}
		}
		step.Correlation = &Correlation{
			AlertIDs:       alertIDs,
			Classification: payload.Classification,
			Window:         Window{Start: toUTC(payload.Window.Start), End: toUTC(payload.Window.End)},
			CorrelatedAt:   toUTC(payload.CorrelatedAt),
		}
	case EventRunStopped:
		payload, err := unmarshalPayload[RunStopped](ev)
		if err != nil {
			return err
		}
		if r.Stopped {
			return nil
		}
		r.Stopped = true
		r.StopReason = payload.Reason
		r.StoppedAt = toUTC(payload.StoppedAt)
	case EventToolboxInventoried:
		payload, err := unmarshalPayload[ToolboxInventoried](ev)
		if err != nil {
			return err
		}
		r.Toolbox = &RunToolbox{
			Tools:         append([]ToolboxTool(nil), payload.Tools...),
			Missing:       append([]string(nil), payload.Missing...),
			Available:     append([]string(nil), payload.Available...),
			Provisionable: append([]string(nil), payload.Provisionable...),
			CheckedAt:     toUTC(payload.CheckedAt),
		}
	case EventToolboxProvisioning:
		payload, err := unmarshalPayload[ToolboxProvisioning](ev)
		if err != nil {
			return err
		}
		if r.Toolbox == nil {
			r.Toolbox = &RunToolbox{}
		}
		r.Toolbox.Provisioning = append(r.Toolbox.Provisioning, ToolboxProvisioning{
			RunID:     payload.RunID,
			Tool:      payload.Tool,
			Method:    payload.Method,
			Pkg:       payload.Pkg,
			StartedAt: toUTC(payload.StartedAt),
		})
	case EventToolboxProvisioned:
		payload, err := unmarshalPayload[ToolboxProvisioned](ev)
		if err != nil {
			return err
		}
		if r.Toolbox == nil {
			r.Toolbox = &RunToolbox{}
		}
		r.Toolbox.Provisions = append(r.Toolbox.Provisions, ToolboxProvisioned{
			RunID:         payload.RunID,
			Tool:          payload.Tool,
			Method:        payload.Method,
			Pkg:           payload.Pkg,
			Prefix:        payload.Prefix,
			Path:          payload.Path,
			ProvisionedAt: toUTC(payload.ProvisionedAt),
		})
	case EventToolboxCleaned:
		payload, err := unmarshalPayload[ToolboxCleaned](ev)
		if err != nil {
			return err
		}
		if r.Toolbox == nil {
			r.Toolbox = &RunToolbox{}
		}
		r.Toolbox.Cleaned = true
		r.Toolbox.CleanedAt = toUTC(payload.RemovedAt)
	case EventPlannerFailed:
		payload, err := unmarshalPayload[PlannerFailed](ev)
		if err != nil {
			return err
		}
		r.PlannerFails = append(r.PlannerFails, PlannerFailed{
			RunID:   payload.RunID,
			ErrorZh: payload.ErrorZh,
			At:      toUTC(payload.At),
		})
	default:
		return fmt.Errorf("未知事件类型：%s", ev.Type)
	}
	return nil
}

func HydrateRun(events []eventstore.Event) (*Run, error) {
	run := NewRun()
	for _, ev := range events {
		if err := run.Apply(ev); err != nil {
			return nil, err
		}
	}
	return run, nil
}
