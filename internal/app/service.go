package app

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"nezha_cyber_offsec/internal/agents/correlator"
	"nezha_cyber_offsec/internal/bus"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/policy"
)

type ServiceOptions struct {
	Store                    eventstore.Store
	Bus                      *bus.Bus
	Now                      func() time.Time
	NewID                    func(prefix string) string
	DefaultMaxSteps          int
	DefaultMaxStepsPerMinute int
	// AllowedActions 为可提出的步骤动作集合；未提供时默认为三种声明式基线。
	AllowedActions []string
}

type Service struct {
	store                    eventstore.Store
	bus                      *bus.Bus
	now                      func() time.Time
	newID                    func(string) string
	gate                     *policy.Gate
	defaultMaxSteps          int
	defaultMaxStepsPerMinute int
	allowedActions           map[string]bool
	mu                       sync.Mutex
	rootCtx                  context.Context
	rootCancel               context.CancelFunc
	runContexts              map[string]context.Context
	runCancels               map[string]context.CancelFunc
	globalKilled             bool
}

func NewService(opts ServiceOptions) *Service {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	newID := opts.NewID
	if newID == nil {
		newID = DefaultID
	}
	maxSteps := opts.DefaultMaxSteps
	if maxSteps <= 0 {
		maxSteps = 30
	}
	maxPerMinute := opts.DefaultMaxStepsPerMinute
	if maxPerMinute <= 0 {
		maxPerMinute = 5
	}
	allowed := map[string]bool{}
	for _, action := range opts.AllowedActions {
		allowed[action] = true
	}
	if len(allowed) == 0 {
		allowed[domain.ActionHTTPBaseline] = true
		allowed[domain.ActionDNSBaseline] = true
		allowed[domain.ActionTLSBaseline] = true
	}
	rootCtx, rootCancel := context.WithCancel(context.Background())
	svc := &Service{
		store:                    opts.Store,
		bus:                      opts.Bus,
		now:                      now,
		newID:                    newID,
		gate:                     policy.NewGate(now),
		defaultMaxSteps:          maxSteps,
		defaultMaxStepsPerMinute: maxPerMinute,
		allowedActions:           allowed,
		rootCtx:                  rootCtx,
		rootCancel:               rootCancel,
		runContexts:              make(map[string]context.Context),
		runCancels:               make(map[string]context.CancelFunc),
	}
	// 恢复持久化的全局 Kill switch（事件溯源，重启后仍生效）
	if opts.Store != nil {
		if events, err := opts.Store.Load(context.Background(), domain.StreamSystemPrefix+"kill_switch"); err == nil && len(events) > 0 {
			svc.globalKilled = true
			svc.rootCancel()
		}
	}
	return svc
}

func (s *Service) Store() eventstore.Store {
	return s.store
}

func (s *Service) nowUTC() time.Time {
	return s.now().UTC()
}

func runStream(runID string) string {
	return domain.StreamRunPrefix + runID
}

func engagementStream(engagementID string) string {
	return domain.StreamEngagementPrefix + engagementID
}

func makeEvent(eventType string, payload any) (eventstore.Event, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return eventstore.Event{}, fmt.Errorf("序列化事件载荷失败：%w", err)
	}
	return eventstore.Event{Type: eventType, Payload: raw}, nil
}

func (s *Service) appendLocked(ctx context.Context, streamID string, expectedVersion int64, events ...eventstore.Event) ([]eventstore.Event, error) {
	for i := range events {
		if events[i].ID == "" {
			events[i].ID = s.newID("evt")
		}
		events[i].StreamID = streamID
		events[i].RecordedAt = s.nowUTC()
	}
	saved, err := s.store.Append(ctx, streamID, expectedVersion, events)
	if err != nil {
		return nil, err
	}
	if s.bus != nil {
		for _, ev := range saved {
			s.bus.Publish(ev)
		}
	}
	return saved, nil
}

func (s *Service) loadRunLocked(ctx context.Context, runID string) (*domain.Run, []eventstore.Event, error) {
	if strings.TrimSpace(runID) == "" {
		return nil, nil, invalidf("运行标识不能为空")
	}
	events, err := s.store.Load(ctx, runStream(runID))
	if err != nil {
		return nil, nil, fmt.Errorf("读取运行事件流失败：%w", err)
	}
	if len(events) == 0 {
		return nil, nil, fmt.Errorf("%w：%s", ErrRunNotFound, runID)
	}
	run, err := domain.HydrateRun(events)
	if err != nil {
		return nil, nil, fmt.Errorf("重建运行状态失败：%w", err)
	}
	return run, events, nil
}

func (s *Service) runContextLocked(runID string) context.Context {
	if ctx, exists := s.runContexts[runID]; exists {
		return ctx
	}
	ctx, cancel := context.WithCancel(s.rootCtx)
	s.runContexts[runID] = ctx
	s.runCancels[runID] = cancel
	return ctx
}

func (s *Service) cancelRunLocked(runID string) {
	if cancel, exists := s.runCancels[runID]; exists {
		cancel()
	}
}

func (s *Service) RunContext(runID string) context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.runContextLocked(runID)
}

func (s *Service) KillSwitchActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.globalKilled
}

func (s *Service) LoadRun(ctx context.Context, runID string) (*domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	run, _, err := s.loadRunLocked(ctx, runID)
	return run, err
}

func (s *Service) loadAllRunsLocked(ctx context.Context) ([]*domain.Run, error) {
	streamIDs, err := s.store.StreamIDs(ctx, domain.StreamRunPrefix)
	if err != nil {
		return nil, fmt.Errorf("读取运行列表失败：%w", err)
	}
	runs := make([]*domain.Run, 0, len(streamIDs))
	for _, streamID := range streamIDs {
		runID := strings.TrimPrefix(streamID, domain.StreamRunPrefix)
		if runID == "" {
			continue
		}
		events, err := s.store.Load(ctx, streamID)
		if err != nil {
			return nil, fmt.Errorf("读取运行事件流失败：%w", err)
		}
		if len(events) == 0 {
			continue
		}
		run, err := domain.HydrateRun(events)
		if err != nil {
			return nil, fmt.Errorf("重建运行状态失败：%w", err)
		}
		runs = append(runs, run)
	}
	sort.Slice(runs, func(i, j int) bool {
		if !runs[i].CreatedAt.Equal(runs[j].CreatedAt) {
			return runs[i].CreatedAt.After(runs[j].CreatedAt)
		}
		return runs[i].ID < runs[j].ID
	})
	return runs, nil
}

func (s *Service) ListRuns(ctx context.Context) ([]*domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadAllRunsLocked(ctx)
}

func validEngagementID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i, r := range id {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		isDigit := r >= '0' && r <= '9'
		if isLetter || isDigit {
			continue
		}
		if i > 0 && (r == '.' || r == '_' || r == '-' || r == ':') {
			continue
		}
		return false
	}
	return true
}

func validToken(value string, allowLong int) bool {
	if value == "" || len(value) > allowLong {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' || r == ':' {
			continue
		}
		return false
	}
	return true
}

func validAgent(value string) bool {
	if value == "" || len(value) > 32 {
		return false
	}
	for _, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

type CreateRunInput struct {
	EngagementID      string
	Allowlist         []string
	WindowStart       time.Time
	WindowEnd         time.Time
	OwnershipVerified bool
	MaxSteps          int
	MaxStepsPerMinute int
}

func (s *Service) CreateRun(ctx context.Context, input CreateRunInput) (*domain.Run, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.globalKilled {
		return nil, ErrKillSwitchActive
	}
	if !validEngagementID(input.EngagementID) {
		return nil, invalidf("授权编号格式无效：需为 1-64 位字母、数字或以 . _ : - 组成")
	}
	if len(input.Allowlist) == 0 {
		return nil, invalidf("允许列表不能为空")
	}
	if len(input.Allowlist) > 50 {
		return nil, invalidf("允许列表条目不能超过 50 个")
	}
	seen := make(map[string]struct{})
	allowlist := make([]string, 0, len(input.Allowlist))
	for _, raw := range input.Allowlist {
		normalized, err := policy.NormalizeAllowlistEntry(raw)
		if err != nil {
			return nil, invalidf("允许列表条目无效：%v", err)
		}
		if _, exists := seen[normalized]; exists {
			continue
		}
		seen[normalized] = struct{}{}
		allowlist = append(allowlist, normalized)
	}
	if len(allowlist) == 0 {
		return nil, invalidf("允许列表不能为空")
	}
	if input.WindowStart.IsZero() || input.WindowEnd.IsZero() {
		return nil, invalidf("授权时间窗起止时间不能为空")
	}
	start := input.WindowStart.UTC()
	end := input.WindowEnd.UTC()
	if !end.After(start) {
		return nil, invalidf("授权时间窗结束时间必须晚于开始时间")
	}
	maxSteps := input.MaxSteps
	if maxSteps == 0 {
		maxSteps = s.defaultMaxSteps
	}
	if maxSteps < 0 || maxSteps > 1000 {
		return nil, invalidf("最大批准步骤额度必须在 1 到 1000 之间")
	}
	maxPerMinute := input.MaxStepsPerMinute
	if maxPerMinute == 0 {
		maxPerMinute = s.defaultMaxStepsPerMinute
	}
	if maxPerMinute < 0 || maxPerMinute > 1000 {
		return nil, invalidf("每分钟最大批准步骤数必须在 1 到 1000 之间")
	}
	now := s.nowUTC()
	scope := domain.ScopeSnapshot{
		EngagementID:      input.EngagementID,
		Allowlist:         allowlist,
		Window:            domain.Window{Start: start, End: end},
		OwnershipVerified: input.OwnershipVerified,
		MaxSteps:          maxSteps,
		MaxStepsPerMinute: maxPerMinute,
		VerifiedAt:        now,
	}
	engPayload := domain.EngagementScopeVerified{
		EngagementID:      scope.EngagementID,
		Allowlist:         append([]string(nil), scope.Allowlist...),
		Window:            scope.Window,
		OwnershipVerified: scope.OwnershipVerified,
		MaxSteps:          scope.MaxSteps,
		MaxStepsPerMinute: scope.MaxStepsPerMinute,
		VerifiedAt:        scope.VerifiedAt,
	}
	engEvent, err := makeEvent(domain.EventEngagementScopeVerified, engPayload)
	if err != nil {
		return nil, err
	}
	existingEngagement, err := s.store.Load(ctx, engagementStream(input.EngagementID))
	if err != nil {
		return nil, fmt.Errorf("读取授权事件流失败：%w", err)
	}
	if _, err := s.appendLocked(ctx, engagementStream(input.EngagementID), int64(len(existingEngagement)), engEvent); err != nil {
		return nil, err
	}
	runID := s.newID("run")
	runPayload := domain.RunCreated{
		RunID:        runID,
		EngagementID: input.EngagementID,
		Scope:        scope,
		CreatedAt:    now,
	}
	runEvent, err := makeEvent(domain.EventRunCreated, runPayload)
	if err != nil {
		return nil, err
	}
	saved, err := s.appendLocked(ctx, runStream(runID), 0, runEvent)
	if err != nil {
		return nil, err
	}
	run := domain.NewRun()
	for _, ev := range saved {
		if err := run.Apply(ev); err != nil {
			return nil, fmt.Errorf("应用运行创建事件失败：%w", err)
		}
	}
	s.runContextLocked(runID)
	return run, nil
}

type ProposeStepInput struct {
	RunID           string
	Agent           string
	Action          string
	Target          string
	Rationale       string
	ExpectedSignals []string
	RevisesStepID   string
}

func (s *Service) validateProposalInput(input ProposeStepInput) error {
	if strings.TrimSpace(input.RunID) == "" {
		return invalidf("运行标识不能为空")
	}
	if !validAgent(input.Agent) {
		return invalidf("代理标识格式无效：仅允许字母、数字、下划线和连字符，长度不超过 32")
	}
	if !s.allowedActions[input.Action] {
		return invalidf("不支持的步骤类型：%s", input.Action)
	}
	if input.Target == "" || len(input.Target) > 253 {
		return invalidf("目标长度必须在 1 到 253 个字符之间")
	}
	rationaleLen := utf8.RuneCountInString(input.Rationale)
	if rationaleLen < 1 || rationaleLen > 500 {
		return invalidf("理由长度必须在 1 到 500 个字符之间")
	}
	if len(input.ExpectedSignals) < 1 || len(input.ExpectedSignals) > 5 {
		return invalidf("预期信号数量必须在 1 到 5 个之间")
	}
	for _, signal := range input.ExpectedSignals {
		signalLen := utf8.RuneCountInString(signal)
		if signalLen < 1 || signalLen > 200 {
			return invalidf("预期信号长度必须在 1 到 200 个字符之间")
		}
	}
	if len(input.RevisesStepID) > 128 {
		return invalidf("修订引用步骤标识长度超过限制")
	}
	return nil
}

func (s *Service) ProposeStep(ctx context.Context, input ProposeStepInput) (*domain.Step, error) {
	if err := s.validateProposalInput(input); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return nil, err
	}
	if run.Stopped {
		return nil, fmt.Errorf("%w：%s", ErrRunStopped, input.RunID)
	}
	if input.RevisesStepID != "" {
		previous, exists := run.Steps[input.RevisesStepID]
		if !exists {
			return nil, invalidf("修订提案引用的步骤不存在：%s", input.RevisesStepID)
		}
		if previous.Action == input.Action {
			return nil, invalidf("修订提案必须使用与失败步骤不同的基线类型")
		}
	}
	now := s.nowUTC()
	stepID := s.newID("step")
	proposalID := s.newID("prop")
	signals := append([]string(nil), input.ExpectedSignals...)
	if signals == nil {
		signals = []string{}
	}
	payload := domain.StepProposed{
		RunID:           input.RunID,
		StepID:          stepID,
		ProposalID:      proposalID,
		Agent:           input.Agent,
		Action:          input.Action,
		Target:          input.Target,
		Rationale:       input.Rationale,
		ExpectedSignals: signals,
		ProposedAt:      now,
		RevisesStepID:   input.RevisesStepID,
	}
	ev, err := makeEvent(domain.EventStepProposed, payload)
	if err != nil {
		return nil, err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return nil, err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return nil, fmt.Errorf("应用步骤提案事件失败：%w", err)
		}
	}
	return cloneStep(run.Steps[stepID]), nil
}

func cloneStep(step *domain.Step) *domain.Step {
	if step == nil {
		return nil
	}
	copied := *step
	copied.ExpectedSignals = append([]string(nil), step.ExpectedSignals...)
	if step.Receipt != nil {
		receipt := *step.Receipt
		copied.Receipt = &receipt
	}
	return &copied
}

func stoppedRejection(stopReason string) (string, string) {
	switch stopReason {
	case domain.StopReasonKillSwitch:
		return domain.ReasonKillSwitch, "Kill switch 已触发，拒绝执行步骤"
	case domain.StopReasonBudgetExhausted:
		return domain.ReasonQuotaExhausted, "运行额度已耗尽，拒绝执行步骤"
	default:
		return domain.ReasonRunStopped, "运行已终止，拒绝执行步骤"
	}
}

func (s *Service) ApproveStep(ctx context.Context, runID, stepID string) (*domain.Step, error) {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(stepID) == "" {
		return nil, invalidf("运行标识和步骤标识不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, runID)
	if err != nil {
		return nil, err
	}
	step, exists := run.Steps[stepID]
	if !exists {
		return nil, fmt.Errorf("%w：%s", ErrStepNotFound, stepID)
	}
	if step.Status != domain.StepStatusProposed {
		return cloneStep(step), nil
	}
	now := s.nowUTC()
	if run.Stopped {
		code, reasonZh := stoppedRejection(run.StopReason)
		payload := domain.StepRejected{
			RunID:      runID,
			StepID:     stepID,
			ProposalID: step.ProposalID,
			ReasonCode: code,
			ReasonZh:   reasonZh,
			RejectedAt: now,
		}
		ev, err := makeEvent(domain.EventStepRejected, payload)
		if err != nil {
			return nil, err
		}
		saved, err := s.appendLocked(ctx, runStream(runID), int64(len(events)), ev)
		if err != nil {
			return nil, err
		}
		for _, stored := range saved {
			if err := run.Apply(stored); err != nil {
				return nil, fmt.Errorf("应用步骤拒绝事件失败：%w", err)
			}
		}
		return cloneStep(run.Steps[stepID]), nil
	}
	decision := s.gate.Evaluate(s.runContextLocked(runID), policy.Input{
		Scope:         run.Scope,
		Action:        step.Action,
		Target:        step.Target,
		ApprovedCount: len(run.Approvals),
		ApprovalTimes: run.Approvals,
	})
	pending := make([]eventstore.Event, 0, 2)
	if decision.Approved {
		payload := domain.StepApproved{
			RunID:      runID,
			StepID:     stepID,
			ApprovedAt: decision.CheckedAt,
			Gate:       decision.Summary,
		}
		ev, err := makeEvent(domain.EventStepApproved, payload)
		if err != nil {
			return nil, err
		}
		pending = append(pending, ev)
	} else {
		payload := domain.StepRejected{
			RunID:      runID,
			StepID:     stepID,
			ProposalID: step.ProposalID,
			ReasonCode: decision.ReasonCode,
			ReasonZh:   decision.ReasonZh,
			RejectedAt: now,
		}
		ev, err := makeEvent(domain.EventStepRejected, payload)
		if err != nil {
			return nil, err
		}
		pending = append(pending, ev)
		if decision.Terminate && !run.Stopped {
			stopPayload := domain.RunStopped{
				RunID:     runID,
				Reason:    decision.StopReason,
				StoppedAt: now,
			}
			stopEvent, err := makeEvent(domain.EventRunStopped, stopPayload)
			if err != nil {
				return nil, err
			}
			pending = append(pending, stopEvent)
		}
	}
	saved, err := s.appendLocked(ctx, runStream(runID), int64(len(events)), pending...)
	if err != nil {
		return nil, err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return nil, fmt.Errorf("应用步骤审批事件失败：%w", err)
		}
	}
	if decision.Terminate {
		s.cancelRunLocked(runID)
	}
	return cloneStep(run.Steps[stepID]), nil
}

type ImportTelemetryInput struct {
	RunID      string
	AlertID    string
	StepID     string
	ObservedAt time.Time
	Source     string
	Rule       string
	Message    string
}

type TelemetryResult struct {
	AlertID   string
	Duplicate bool
}

func validateTelemetryInput(input ImportTelemetryInput) error {
	if strings.TrimSpace(input.RunID) == "" {
		return invalidf("运行标识不能为空")
	}
	if !validToken(input.AlertID, 128) {
		return invalidf("警报标识格式无效：需为 1-128 位字母、数字或 . _ : -")
	}
	if input.StepID != "" && !validToken(input.StepID, 128) {
		return invalidf("步骤标识格式无效：需为 1-128 位字母、数字或 . _ : -")
	}
	if input.ObservedAt.IsZero() {
		return invalidf("观测时间不能为空")
	}
	if strings.TrimSpace(input.Source) == "" || utf8.RuneCountInString(input.Source) > 128 {
		return invalidf("遥测来源长度必须在 1 到 128 个字符之间")
	}
	if strings.TrimSpace(input.Rule) == "" || utf8.RuneCountInString(input.Rule) > 128 {
		return invalidf("遥测规则名称长度必须在 1 到 128 个字符之间")
	}
	if utf8.RuneCountInString(input.Message) > 1000 {
		return invalidf("遥测消息长度不能超过 1000 个字符")
	}
	return nil
}

func (s *Service) ImportTelemetry(ctx context.Context, input ImportTelemetryInput) (TelemetryResult, error) {
	if err := validateTelemetryInput(input); err != nil {
		return TelemetryResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return TelemetryResult{}, err
	}
	if _, exists := run.Alerts[input.AlertID]; exists {
		return TelemetryResult{AlertID: input.AlertID, Duplicate: true}, nil
	}
	payload := domain.TelemetryImported{
		RunID:      input.RunID,
		AlertID:    input.AlertID,
		StepID:     input.StepID,
		ObservedAt: input.ObservedAt.UTC(),
		Source:     input.Source,
		Rule:       input.Rule,
		Message:    input.Message,
	}
	ev, err := makeEvent(domain.EventTelemetryImported, payload)
	if err != nil {
		return TelemetryResult{}, err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return TelemetryResult{}, err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return TelemetryResult{}, fmt.Errorf("应用遥测导入事件失败：%w", err)
		}
	}
	return TelemetryResult{AlertID: input.AlertID, Duplicate: false}, nil
}

type CorrelationInput struct {
	RunID          string
	StepID         string
	AlertIDs       []string
	Classification string
	Window         domain.Window
}

func (s *Service) RecordCorrelation(ctx context.Context, input CorrelationInput) error {
	switch input.Classification {
	case domain.ClassificationDetected, domain.ClassificationMissed, domain.ClassificationNoisy:
	default:
		return invalidf("关联分类无效：仅允许 detected、missed、noisy")
	}
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.StepID) == "" {
		return invalidf("运行标识和步骤标识不能为空")
	}
	if input.Window.Start.IsZero() || input.Window.End.IsZero() || input.Window.End.Before(input.Window.Start) {
		return invalidf("关联窗口无效")
	}
	alertIDs := append([]string(nil), input.AlertIDs...)
	if alertIDs == nil {
		alertIDs = []string{}
	}
	sort.Strings(alertIDs)
	compacted := alertIDs[:0]
	for _, id := range alertIDs {
		if len(compacted) == 0 || compacted[len(compacted)-1] != id {
			compacted = append(compacted, id)
		}
	}
	alertIDs = compacted
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	step, exists := run.Steps[input.StepID]
	if !exists {
		return fmt.Errorf("%w：%s", ErrStepNotFound, input.StepID)
	}
	if step.Status != domain.StepStatusCompleted {
		return invalidf("步骤尚未完成，无法记录关联结果")
	}
	window := domain.Window{Start: input.Window.Start.UTC(), End: input.Window.End.UTC()}
	result := correlator.Result{Classification: input.Classification, AlertIDs: alertIDs, Window: window}
	if correlator.SameAsCurrent(step.Correlation, result) {
		return nil
	}
	payload := domain.TelemetryCorrelated{
		RunID:          input.RunID,
		StepID:         input.StepID,
		AlertIDs:       alertIDs,
		Classification: input.Classification,
		Window:         window,
		CorrelatedAt:   s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventTelemetryCorrelated, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用遥测关联事件失败：%w", err)
		}
	}
	return nil
}

type CompleteStepInput struct {
	RunID   string
	StepID  string
	Receipt domain.Receipt
}

func (s *Service) CompleteStep(ctx context.Context, input CompleteStepInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.StepID) == "" {
		return invalidf("运行标识和步骤标识不能为空")
	}
	if strings.TrimSpace(input.Receipt.Status) == "" || utf8.RuneCountInString(input.Receipt.Status) > 32 {
		return invalidf("回执状态长度必须在 1 到 32 个字符之间")
	}
	if input.Receipt.ElapsedMS < 0 {
		return invalidf("回执耗时不能为负数")
	}
	if !input.Receipt.Simulated {
		if strings.TrimSpace(input.Receipt.Tool) == "" || utf8.RuneCountInString(input.Receipt.Tool) > 64 {
			return invalidf("真实回执必须携带工具名且长度不超过 64 个字符")
		}
		switch input.Receipt.Status {
		case "ok", "failed", "unavailable":
		default:
			return invalidf("真实回执状态无效：仅允许 ok、failed、unavailable")
		}
		if input.Receipt.ExitCode < -1 {
			return invalidf("真实回执退出码无效")
		}
		if input.Receipt.ErrorZh != "" && utf8.RuneCountInString(input.Receipt.ErrorZh) > 500 {
			return invalidf("真实回执失败原因长度不能超过 500 个字符")
		}
		if input.Receipt.OutputHash != "" && (len(input.Receipt.OutputHash) != 64) {
			return invalidf("真实回执输出哈希必须为 64 位十六进制")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return fmt.Errorf("%w：%s", ErrRunStopped, input.RunID)
	}
	step, exists := run.Steps[input.StepID]
	if !exists {
		return fmt.Errorf("%w：%s", ErrStepNotFound, input.StepID)
	}
	if step.Status != domain.StepStatusApproved {
		return invalidf("步骤状态不允许写入完成回执：%s", step.Status)
	}
	payload := domain.StepCompleted{
		RunID:       input.RunID,
		StepID:      input.StepID,
		CompletedAt: s.nowUTC(),
		Receipt:     input.Receipt,
	}
	ev, err := makeEvent(domain.EventStepCompleted, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用步骤完成事件失败：%w", err)
		}
	}
	return nil
}

func (s *Service) RejectBeforeExecution(ctx context.Context, runID, stepID string) error {
	return s.RejectApprovedStep(ctx, runID, stepID, domain.ReasonOutsideTimeWindow, "执行前复核：当前 UTC 时间不在授权时间窗内，拒绝执行步骤")
}

// RejectApprovedStep 把已批准但尚未执行的步骤写入拒绝事件（步骤非 approved 时静默忽略）。
func (s *Service) RejectApprovedStep(ctx context.Context, runID, stepID, reasonCode, reasonZh string) error {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(stepID) == "" {
		return invalidf("运行标识和步骤标识不能为空")
	}
	if reasonCode == "" || reasonZh == "" {
		return invalidf("拒绝原因不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, runID)
	if err != nil {
		return err
	}
	step, exists := run.Steps[stepID]
	if !exists {
		return fmt.Errorf("%w：%s", ErrStepNotFound, stepID)
	}
	if step.Status != domain.StepStatusApproved {
		return nil
	}
	payload := domain.StepRejected{
		RunID:      runID,
		StepID:     stepID,
		ProposalID: step.ProposalID,
		ReasonCode: reasonCode,
		ReasonZh:   reasonZh,
		RejectedAt: s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventStepRejected, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(runID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用步骤拒绝事件失败：%w", err)
		}
	}
	return nil
}

// InventoriedToolboxInput 是工具盘点事件的输入。
type InventoriedToolboxInput struct {
	RunID         string
	Tools         []domain.ToolboxTool
	Missing       []string
	Available     []string
	Provisionable []string
}

// InventoriedToolbox 写入工具盘点快照事件（运行级，供审计与重放）。
func (s *Service) InventoriedToolbox(ctx context.Context, input InventoriedToolboxInput) error {
	if strings.TrimSpace(input.RunID) == "" {
		return invalidf("运行标识不能为空")
	}
	tools := append([]domain.ToolboxTool(nil), input.Tools...)
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	missing := append([]string(nil), input.Missing...)
	sort.Strings(missing)
	available := append([]string(nil), input.Available...)
	sort.Strings(available)
	provisionable := append([]string(nil), input.Provisionable...)
	sort.Strings(provisionable)
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return fmt.Errorf("%w：%s", ErrRunStopped, input.RunID)
	}
	payload := domain.ToolboxInventoried{
		RunID:         input.RunID,
		Tools:         tools,
		Missing:       missing,
		Available:     available,
		Provisionable: provisionable,
		CheckedAt:     s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventToolboxInventoried, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用工具盘点事件失败：%w", err)
		}
	}
	return nil
}

// BeginProvisioningInput 是自动安装开始事件的输入。
type BeginProvisioningInput struct {
	RunID  string
	Tool   string
	Method string
	Pkg    string
}

// BeginProvisioning 写入工具自动安装开始事件（供控制台展示安装进度）。
func (s *Service) BeginProvisioning(ctx context.Context, input BeginProvisioningInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.Tool) == "" {
		return invalidf("运行标识与工具名不能为空")
	}
	if utf8.RuneCountInString(input.Method) > 32 {
		return invalidf("安装方法字段长度超出限制")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return fmt.Errorf("%w：%s", ErrRunStopped, input.RunID)
	}
	payload := domain.ToolboxProvisioning{
		RunID:     input.RunID,
		Tool:      input.Tool,
		Method:    input.Method,
		Pkg:       input.Pkg,
		StartedAt: s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventToolboxProvisioning, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用工具安装开始事件失败：%w", err)
		}
	}
	return nil
}

// ProvisionedToolboxInput 是自动安装事件的输入。
type ProvisionedToolboxInput struct {
	RunID  string
	Tool   string
	Method string
	Pkg    string
	Prefix string
	Path   string
}

// ProvisionedToolbox 写入自动安装台账事件。
func (s *Service) ProvisionedToolbox(ctx context.Context, input ProvisionedToolboxInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.Tool) == "" {
		return invalidf("运行标识与工具名不能为空")
	}
	if utf8.RuneCountInString(input.Method) > 32 || utf8.RuneCountInString(input.Prefix) > 512 || utf8.RuneCountInString(input.Path) > 1024 {
		return invalidf("安装台账字段长度超出限制")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return fmt.Errorf("%w：%s", ErrRunStopped, input.RunID)
	}
	payload := domain.ToolboxProvisioned{
		RunID:         input.RunID,
		Tool:          input.Tool,
		Method:        input.Method,
		Pkg:           input.Pkg,
		Prefix:        input.Prefix,
		Path:          input.Path,
		ProvisionedAt: s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventToolboxProvisioned, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用工具安装事件失败：%w", err)
		}
	}
	return nil
}

// CleanedToolboxInput 是临时前缀清理事件的输入。
type CleanedToolboxInput struct {
	RunID  string
	Prefix string
}

// CleanedToolbox 写入临时前缀清理台账事件；重复调用直接忽略。
func (s *Service) CleanedToolbox(ctx context.Context, input CleanedToolboxInput) error {
	if strings.TrimSpace(input.RunID) == "" {
		return invalidf("运行标识不能为空")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Toolbox != nil && run.Toolbox.Cleaned {
		return nil
	}
	payload := domain.ToolboxCleaned{
		RunID:     input.RunID,
		Prefix:    input.Prefix,
		RemovedAt: s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventToolboxCleaned, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用工具清理事件失败：%w", err)
		}
	}
	return nil
}

// maxOutputChunksPerStep 限制单步骤写入的输出分块数量，防止事件流无限膨胀。
const maxOutputChunksPerStep = 200

// maxOutputChunkRunes 限制单个输出分块的字符数。
const maxOutputChunkRunes = 4096

// BeginExecutionInput 是步骤开始执行事件的输入。
type BeginExecutionInput struct {
	RunID      string
	StepID     string
	Tool       string
	Capability string
	Target     string
	Argv       []string
}

// BeginExecution 写入步骤开始真实执行的事件（供控制台实时展示当前动作）。
func (s *Service) BeginExecution(ctx context.Context, input BeginExecutionInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.StepID) == "" {
		return invalidf("运行标识和步骤标识不能为空")
	}
	if strings.TrimSpace(input.Tool) == "" || utf8.RuneCountInString(input.Tool) > 64 {
		return invalidf("工具名长度必须在 1 到 64 个字符之间")
	}
	if strings.TrimSpace(input.Capability) == "" || utf8.RuneCountInString(input.Capability) > 64 {
		return invalidf("能力名长度必须在 1 到 64 个字符之间")
	}
	if len(input.Argv) > 32 {
		return invalidf("参数摘要不能超过 32 项")
	}
	for _, item := range input.Argv {
		if utf8.RuneCountInString(item) > 200 {
			return invalidf("参数摘要单项长度不能超过 200 个字符")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return fmt.Errorf("%w：%s", ErrRunStopped, input.RunID)
	}
	step, exists := run.Steps[input.StepID]
	if !exists {
		return fmt.Errorf("%w：%s", ErrStepNotFound, input.StepID)
	}
	if step.Status != domain.StepStatusApproved {
		return invalidf("步骤状态不允许开始执行：%s", step.Status)
	}
	if step.Executing != nil {
		return invalidf("步骤重复开始执行：%s", input.StepID)
	}
	argv := append([]string(nil), input.Argv...)
	if argv == nil {
		argv = []string{}
	}
	payload := domain.StepExecuting{
		RunID:      input.RunID,
		StepID:     input.StepID,
		Tool:       input.Tool,
		Capability: input.Capability,
		Target:     input.Target,
		Argv:       argv,
		StartedAt:  s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventStepExecuting, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用步骤执行开始事件失败：%w", err)
		}
	}
	return nil
}

// AppendOutputInput 是步骤执行输出分块事件的输入。
type AppendOutputInput struct {
	RunID  string
	StepID string
	Seq    int
	Chunk  string
}

// AppendStepOutput 写入执行输出分块；运行已停止或分块超限时静默忽略。
func (s *Service) AppendStepOutput(ctx context.Context, input AppendOutputInput) error {
	if strings.TrimSpace(input.RunID) == "" || strings.TrimSpace(input.StepID) == "" {
		return invalidf("运行标识和步骤标识不能为空")
	}
	if input.Seq < 0 {
		return invalidf("输出分块序号不能为负数")
	}
	if input.Chunk == "" {
		return invalidf("输出分块不能为空")
	}
	if utf8.RuneCountInString(input.Chunk) > maxOutputChunkRunes {
		input.Chunk = string([]rune(input.Chunk)[:maxOutputChunkRunes])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return nil
	}
	step, exists := run.Steps[input.StepID]
	if !exists {
		return fmt.Errorf("%w：%s", ErrStepNotFound, input.StepID)
	}
	if step.Executing == nil {
		return invalidf("步骤尚未开始执行，无法写入输出分块")
	}
	if len(step.Executing.OutputChunks) >= maxOutputChunksPerStep {
		return nil
	}
	payload := domain.StepOutput{
		RunID:  input.RunID,
		StepID: input.StepID,
		Seq:    input.Seq,
		Chunk:  input.Chunk,
		At:     s.nowUTC(),
	}
	ev, err := makeEvent(domain.EventStepOutput, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用步骤输出分块事件失败：%w", err)
		}
	}
	return nil
}

// RecordPlannerFailureInput 是规划失败事件的输入。
type RecordPlannerFailureInput struct {
	RunID   string
	ErrorZh string
}

// RecordPlannerFailure 写入规划子代理调用失败事件（供控制台展示；已停止的运行静默忽略）。
func (s *Service) RecordPlannerFailure(ctx context.Context, input RecordPlannerFailureInput) error {
	if strings.TrimSpace(input.RunID) == "" {
		return invalidf("运行标识不能为空")
	}
	if input.ErrorZh == "" {
		return invalidf("失败原因不能为空")
	}
	if utf8.RuneCountInString(input.ErrorZh) > 200 {
		input.ErrorZh = string([]rune(input.ErrorZh)[:200])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	run, events, err := s.loadRunLocked(ctx, input.RunID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return nil
	}
	payload := domain.PlannerFailed{RunID: input.RunID, ErrorZh: input.ErrorZh, At: s.nowUTC()}
	ev, err := makeEvent(domain.EventPlannerFailed, payload)
	if err != nil {
		return err
	}
	saved, err := s.appendLocked(ctx, runStream(input.RunID), int64(len(events)), ev)
	if err != nil {
		return err
	}
	for _, stored := range saved {
		if err := run.Apply(stored); err != nil {
			return fmt.Errorf("应用规划失败事件失败：%w", err)
		}
	}
	return nil
}

// RejectOrphanApprovedSteps 把崩溃重启后残留的「已批准未完成」步骤写入拒绝事件（fail-closed），
// 返回处理的步骤数；仅处理未停止的运行。
func (s *Service) RejectOrphanApprovedSteps(ctx context.Context) (int, error) {
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	streamIDs, err := s.store.StreamIDs(ctx, domain.StreamRunPrefix)
	if err != nil {
		return 0, fmt.Errorf("读取运行列表失败：%w", err)
	}
	rejected := 0
	for _, streamID := range streamIDs {
		events, err := s.store.Load(ctx, streamID)
		if err != nil {
			return rejected, fmt.Errorf("读取运行事件流失败：%w", err)
		}
		if len(events) == 0 {
			continue
		}
		run, err := domain.HydrateRun(events)
		if err != nil {
			return rejected, fmt.Errorf("重建运行状态失败：%w", err)
		}
		if run.Stopped {
			continue
		}
		version := int64(len(events))
		for _, stepID := range run.StepOrder {
			step := run.Steps[stepID]
			if step == nil || step.Status != domain.StepStatusApproved {
				continue
			}
			payload := domain.StepRejected{
				RunID:      run.ID,
				StepID:     stepID,
				ProposalID: step.ProposalID,
				ReasonCode: domain.ReasonEngineRestart,
				ReasonZh:   "服务重启：未完成的执行已作废，请重新触发规划",
				RejectedAt: s.nowUTC(),
			}
			ev, err := makeEvent(domain.EventStepRejected, payload)
			if err != nil {
				return rejected, err
			}
			saved, err := s.appendLocked(ctx, streamID, version, ev)
			if err != nil {
				return rejected, err
			}
			version += int64(len(saved))
			for _, stored := range saved {
				if err := run.Apply(stored); err != nil {
					return rejected, fmt.Errorf("应用孤儿步骤拒绝事件失败：%w", err)
				}
			}
			rejected++
		}
	}
	return rejected, nil
}

func (s *Service) TriggerKillSwitch(ctx context.Context, runID string) (int, error) {
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if runID != "" {
		run, events, err := s.loadRunLocked(ctx, runID)
		if err != nil {
			return 0, err
		}
		s.cancelRunLocked(runID)
		if run.Stopped {
			return 0, nil
		}
		payload := domain.RunStopped{RunID: runID, Reason: domain.StopReasonKillSwitch, StoppedAt: s.nowUTC()}
		ev, err := makeEvent(domain.EventRunStopped, payload)
		if err != nil {
			return 0, err
		}
		if _, err := s.appendLocked(ctx, runStream(runID), int64(len(events)), ev); err != nil {
			return 0, err
		}
		return 1, nil
	}
	// 全局 Kill switch：先持久化事件（重启后仍生效），再终止全部活跃运行
	if !s.globalKilled {
		payload := domain.SystemKillSwitch{EngagedAt: s.nowUTC()}
		ev, err := makeEvent(domain.EventSystemKillSwitch, payload)
		if err != nil {
			return 0, err
		}
		if _, err := s.appendLocked(ctx, domain.StreamSystemPrefix+"kill_switch", 0, ev); err != nil {
			return 0, err
		}
		s.globalKilled = true
	}
	s.rootCancel()
	stopped, err := s.stopActiveLocked(ctx, domain.StopReasonKillSwitch)
	if err != nil {
		return stopped, err
	}
	return stopped, nil
}

func (s *Service) StopActiveRuns(ctx context.Context, reason string) (int, error) {
	switch reason {
	case domain.StopReasonShutdown, domain.StopReasonManual:
	default:
		return 0, invalidf("不支持的终止原因：%s", reason)
	}
	ctx = context.WithoutCancel(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopActiveLocked(ctx, reason)
}

func (s *Service) stopActiveLocked(ctx context.Context, reason string) (int, error) {
	streamIDs, err := s.store.StreamIDs(ctx, domain.StreamRunPrefix)
	if err != nil {
		return 0, fmt.Errorf("读取运行列表失败：%w", err)
	}
	stopped := 0
	for _, streamID := range streamIDs {
		runID := strings.TrimPrefix(streamID, domain.StreamRunPrefix)
		if runID == "" {
			continue
		}
		events, err := s.store.Load(ctx, streamID)
		if err != nil {
			return stopped, fmt.Errorf("读取运行事件流失败：%w", err)
		}
		if len(events) == 0 {
			continue
		}
		run, err := domain.HydrateRun(events)
		if err != nil {
			return stopped, fmt.Errorf("重建运行状态失败：%w", err)
		}
		s.cancelRunLocked(runID)
		if run.Stopped {
			continue
		}
		payload := domain.RunStopped{RunID: runID, Reason: reason, StoppedAt: s.nowUTC()}
		ev, err := makeEvent(domain.EventRunStopped, payload)
		if err != nil {
			return stopped, err
		}
		if _, err := s.appendLocked(ctx, streamID, int64(len(events)), ev); err != nil {
			return stopped, err
		}
		stopped++
	}
	return stopped, nil
}

func (s *Service) ActiveRunCount(ctx context.Context) (int, error) {
	runs, err := s.ListRuns(ctx)
	if err != nil {
		return 0, err
	}
	active := 0
	for _, run := range runs {
		if !run.Stopped {
			active++
		}
	}
	return active, nil
}
