package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nezha_cyber_offsec/internal/agents/correlator"
	"nezha_cyber_offsec/internal/agents/planner"
	"nezha_cyber_offsec/internal/bus"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/policy"
	"nezha_cyber_offsec/internal/projections"
	"nezha_cyber_offsec/internal/runners"
	"nezha_cyber_offsec/internal/toolbox"
)

const (
	maxRetestDepth    = 2
	maxRetestsPerRun  = 4
	executionTimeout  = 30 * time.Second
	eventBufferSize   = 1024
	defaultCorrWindow = 2 * time.Minute

	// ExecModeStub 为默认执行模式：仅安全桩。
	ExecModeStub = "stub"
	// ExecModeReal 为真实执行模式：解析能力并执行真实工具。
	ExecModeReal = "real"
)

type PlanDrafter interface {
	Draft(ctx context.Context, input planner.PlanInput) ([]planner.Suggestion, error)
}

type EngineOptions struct {
	Service     *Service
	Bus         *bus.Bus
	Projections *projections.Registry
	Planner     PlanDrafter
	Executor    runners.Executor
	// 真实执行模式选项（Mode=real 时生效；Executor 在 stub 模式下使用）。
	Mode               string // stub | real（默认 stub）
	Secret             []byte // HMAC 归因密钥
	Registry           *toolbox.Registry
	Inventory          *toolbox.Inventory
	ArtifactDir        string // 产物落盘根目录
	Wordlist           string // 目录枚举词表路径（可选）
	ToolPrefixBase     string // 每运行临时工具前缀基目录
	AutoProvision      bool   // 缺失工具自动安装
	AutoConfirmExploit bool   // 利用类步骤免人工确认（默认 false，fail-closed）
	IsRoot             bool   // 当前进程是否 root（影响 RequiresRoot 工具的选择）

	ExecutionTimeout  time.Duration // 单步骤执行超时（默认 30 秒）
	CorrelationWindow time.Duration
	Now               func() time.Time
	Logger            *slog.Logger
}

type Engine struct {
	svc          *Service
	bus          *bus.Bus
	projections  *projections.Registry
	planner      PlanDrafter
	executor     runners.Executor
	corrWindow   time.Duration
	execTimeout  time.Duration
	now          func() time.Time
	logger       *slog.Logger
	mu           sync.Mutex
	started      bool
	shuttingDown bool
	cancelSub    func()
	consumerDone chan struct{}
	wg           sync.WaitGroup
	planLocksMu  sync.Mutex
	planLocks    map[string]*sync.Mutex

	mode               string
	registry           *toolbox.Registry
	inventory          *toolbox.Inventory
	autoConfirmExploit bool
	isRoot             bool

	provisionersMu sync.Mutex
	provisioners   map[string]*toolbox.Provisioner
	toolPrefixBase string
}

func NewEngine(opts EngineOptions) *Engine {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	window := opts.CorrelationWindow
	if window <= 0 {
		window = defaultCorrWindow
	}
	execTimeout := opts.ExecutionTimeout
	if execTimeout <= 0 {
		execTimeout = executionTimeout
	}
	projectionRegistry := opts.Projections
	if projectionRegistry == nil {
		projectionRegistry = projections.NewRegistry()
	}
	mode := opts.Mode
	if mode == "" {
		mode = ExecModeStub
	}
	registry := opts.Registry
	if registry == nil {
		registry = toolbox.DefaultRegistry()
	}
	inventory := opts.Inventory
	if inventory == nil {
		inventory = &toolbox.Inventory{Found: make(map[string]toolbox.FoundTool)}
	}
	isRoot := opts.IsRoot || os.Geteuid() == 0
	e := &Engine{
		svc:         opts.Service,
		bus:         opts.Bus,
		projections: projectionRegistry,
		planner:     opts.Planner,
		executor:    opts.Executor,
		corrWindow:  window,
		execTimeout: execTimeout,
		now:         now,
		logger:      logger,
		planLocks:   make(map[string]*sync.Mutex),

		mode:               mode,
		registry:           registry,
		inventory:          inventory,
		autoConfirmExploit: opts.AutoConfirmExploit,
		isRoot:             isRoot,

		provisioners:   make(map[string]*toolbox.Provisioner),
		toolPrefixBase: opts.ToolPrefixBase,
	}
	if mode == ExecModeReal {
		commandExecutor := runners.NewCommandExecutor(registry, nil, inventory, opts.Secret, opts.ArtifactDir)
		commandExecutor.ProvisionerFor = e.provisionerFor
		commandExecutor.Timeout = execTimeout
		commandExecutor.Wordlist = opts.Wordlist
		commandExecutor.AllowProvision = opts.AutoProvision
		commandExecutor.IsRoot = isRoot
		commandExecutor.Now = now
		e.executor = commandExecutor
	} else if e.executor == nil {
		e.executor = runners.NewStubExecutor(opts.Secret, now)
	}
	return e
}

// provisionerFor 返回（并按需创建）指定运行的独立安装器。
func (e *Engine) provisionerFor(runID string) *toolbox.Provisioner {
	e.provisionersMu.Lock()
	defer e.provisionersMu.Unlock()
	provisioner, exists := e.provisioners[runID]
	if !exists {
		prefix := filepath.Join(e.toolPrefixBase, runID, "toolbin")
		provisioner = toolbox.NewProvisioner(e.registry, prefix)
		e.provisioners[runID] = provisioner
	}
	return provisioner
}

func (e *Engine) Service() *Service {
	return e.svc
}

func (e *Engine) Projections() *projections.Registry {
	return e.projections
}

func (e *Engine) SubscribeEvents(buffer int) (<-chan eventstore.Event, func()) {
	return e.bus.Subscribe(buffer)
}

func (e *Engine) Start(ctx context.Context) error {
	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		return errors.New("引擎已启动")
	}
	e.mu.Unlock()
	allEvents, err := e.svc.Store().LoadAll(ctx)
	if err != nil {
		return fmt.Errorf("加载事件历史失败：%w", err)
	}
	for _, ev := range allEvents {
		if err := e.projections.Apply(ev); err != nil {
			return fmt.Errorf("重放历史事件失败：%w", err)
		}
	}
	eventsCh, cancelSub := e.bus.Subscribe(eventBufferSize)
	e.mu.Lock()
	e.started = true
	e.cancelSub = cancelSub
	e.consumerDone = make(chan struct{})
	e.mu.Unlock()
	go e.consume(eventsCh, e.consumerDone)
	return nil
}

func (e *Engine) spawnWorker(fn func()) bool {
	e.mu.Lock()
	if e.shuttingDown {
		e.mu.Unlock()
		return false
	}
	e.wg.Add(1)
	e.mu.Unlock()
	go func() {
		defer e.wg.Done()
		fn()
	}()
	return true
}

func (e *Engine) consume(eventsCh <-chan eventstore.Event, done chan struct{}) {
	defer close(done)
	for ev := range eventsCh {
		if err := e.projections.Apply(ev); err != nil {
			e.logger.Warn("应用事件投影失败", "event_id", ev.ID, "event_type", ev.Type, "error", err)
		}
		e.handleEvent(ev)
	}
}

func (e *Engine) handleEvent(ev eventstore.Event) {
	runID := strings.TrimPrefix(ev.StreamID, domain.StreamRunPrefix)
	if runID == ev.StreamID || runID == "" {
		return
	}
	switch ev.Type {
	case domain.EventRunCreated:
		if e.mode == ExecModeReal {
			e.spawnWorker(func() { e.inventoryRun(runID) })
		}
		e.schedulePlan(runID, "")
	case domain.EventStepProposed:
		var payload domain.StepProposed
		if err := decodePayload(ev.Payload, &payload); err != nil {
			e.logger.Warn("解析步骤提案事件失败", "run_id", runID, "error", err)
			return
		}
		if _, err := e.svc.ApproveStep(context.Background(), runID, payload.StepID); err != nil {
			e.logger.Warn("自动审批步骤失败", "run_id", runID, "step_id", payload.StepID, "error", err)
		}
	case domain.EventStepApproved:
		var payload domain.StepApproved
		if err := decodePayload(ev.Payload, &payload); err != nil {
			e.logger.Warn("解析步骤批准事件失败", "run_id", runID, "error", err)
			return
		}
		e.spawnWorker(func() {
			e.executeStep(runID, payload.StepID)
		})
	case domain.EventStepRejected:
		var payload domain.StepRejected
		if err := decodePayload(ev.Payload, &payload); err != nil {
			e.logger.Warn("解析步骤拒绝事件失败", "run_id", runID, "error", err)
			return
		}
		switch payload.ReasonCode {
		case domain.ReasonKillSwitch, domain.ReasonQuotaExhausted, domain.ReasonRunStopped:
			return
		}
		e.schedulePlan(runID, payload.StepID)
	case domain.EventStepCompleted:
		var payload domain.StepCompleted
		if err := decodePayload(ev.Payload, &payload); err != nil {
			e.logger.Warn("解析步骤完成事件失败", "run_id", runID, "error", err)
			return
		}
		e.correlate(runID, payload.StepID)
		if payload.Receipt.Status != "ok" {
			e.schedulePlan(runID, payload.StepID)
		}
	case domain.EventTelemetryImported:
		var payload domain.TelemetryImported
		if err := decodePayload(ev.Payload, &payload); err != nil {
			e.logger.Warn("解析遥测导入事件失败", "run_id", runID, "error", err)
			return
		}
		if payload.StepID != "" {
			e.correlate(runID, payload.StepID)
		}
	case domain.EventRunStopped:
		if e.mode == ExecModeReal {
			e.spawnWorker(func() { e.cleanupToolbox(runID) })
		}
	}
}

// inventoryRun 在真实模式下把运行级工具盘点写入台账。
func (e *Engine) inventoryRun(runID string) {
	if e.registry == nil || e.inventory == nil {
		return
	}
	tools := make([]domain.ToolboxTool, 0, len(e.inventory.Found))
	for _, found := range e.inventory.Found {
		tools = append(tools, domain.ToolboxTool{Name: found.Name, Path: found.Path, Version: found.Version})
	}
	err := e.svc.InventoriedToolbox(context.Background(), InventoriedToolboxInput{
		RunID:         runID,
		Tools:         tools,
		Missing:       e.inventory.MissingTools(e.registry),
		Available:     e.inventory.AvailableCapabilities(e.registry, e.isRoot),
		Provisionable: e.inventory.ProvisionableCapabilities(e.registry, e.isRoot),
	})
	if err != nil {
		e.logger.Warn("写入工具盘点事件失败", "run_id", runID, "error", err)
	}
}

// cleanupToolbox 在运行停止后清理该运行的临时工具前缀并写入台账。
func (e *Engine) cleanupToolbox(runID string) {
	e.provisionersMu.Lock()
	provisioner, exists := e.provisioners[runID]
	if exists {
		delete(e.provisioners, runID)
	}
	e.provisionersMu.Unlock()
	if !exists {
		return
	}
	if err := provisioner.Cleanup(context.Background()); err != nil {
		e.logger.Warn("清理临时工具前缀失败", "run_id", runID, "error", err)
	}
	if err := e.svc.CleanedToolbox(context.Background(), CleanedToolboxInput{RunID: runID, Prefix: provisioner.Prefix}); err != nil {
		e.logger.Warn("写入工具清理事件失败", "run_id", runID, "error", err)
	}
}

// availableActions 返回本次运行规划器可用的动作目录。
func (e *Engine) availableActions() []string {
	if e.mode == ExecModeReal && e.registry != nil {
		return e.registry.CapabilityNames()
	}
	return planner.DefaultActions
}

func decodePayload(raw []byte, target any) error {
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("解析事件载荷失败：%w", err)
	}
	return nil
}

func (e *Engine) correlate(runID, stepID string) {
	run, err := e.svc.LoadRun(context.Background(), runID)
	if err != nil {
		e.logger.Warn("关联前读取运行失败", "run_id", runID, "step_id", stepID, "error", err)
		return
	}
	step, exists := run.Steps[stepID]
	if !exists || step.Status != domain.StepStatusCompleted {
		return
	}
	result, ok := correlator.Analyze(run, stepID, e.corrWindow)
	if !ok {
		return
	}
	if correlator.SameAsCurrent(step.Correlation, result) {
		return
	}
	if err := e.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          runID,
		StepID:         stepID,
		AlertIDs:       result.AlertIDs,
		Classification: result.Classification,
		Window:         result.Window,
	}); err != nil {
		e.logger.Warn("写入关联结果失败", "run_id", runID, "step_id", stepID, "error", err)
	}
}

func (e *Engine) planLock(runID string) *sync.Mutex {
	e.planLocksMu.Lock()
	defer e.planLocksMu.Unlock()
	lock, exists := e.planLocks[runID]
	if !exists {
		lock = &sync.Mutex{}
		e.planLocks[runID] = lock
	}
	return lock
}

func (e *Engine) schedulePlan(runID, hintStepID string) {
	if e == nil || e.planner == nil {
		return
	}
	e.spawnWorker(func() {
		e.planRun(runID, hintStepID)
	})
}

func retestDepth(run *domain.Run, stepID string) int {
	depth := 0
	current := run.Steps[stepID]
	for current != nil && current.RevisesStepID != "" {
		depth++
		if depth > 32 {
			break
		}
		current = run.Steps[current.RevisesStepID]
	}
	return depth
}

func canRetest(run *domain.Run, hintStepID string) bool {
	step, exists := run.Steps[hintStepID]
	if !exists || run.Stopped {
		return false
	}
	failed := step.Status == domain.StepStatusRejected
	if step.Status == domain.StepStatusCompleted && step.Receipt != nil && step.Receipt.Status != "ok" {
		failed = true
	}
	if !failed {
		return false
	}
	switch step.ReasonCode {
	case domain.ReasonKillSwitch, domain.ReasonQuotaExhausted, domain.ReasonRunStopped:
		return false
	}
	if retestDepth(run, hintStepID) >= maxRetestDepth {
		return false
	}
	revisions := 0
	for _, candidate := range run.Steps {
		if candidate.RevisesStepID != "" {
			revisions++
		}
	}
	if revisions >= maxRetestsPerRun {
		return false
	}
	return true
}

func buildPlanInput(run *domain.Run, hint *planner.RetestHint, availableActions []string) planner.PlanInput {
	recent := make([]planner.RecentStep, 0, 10)
	for i := len(run.StepOrder) - 1; i >= 0 && len(recent) < 10; i-- {
		step := run.Steps[run.StepOrder[i]]
		if step == nil {
			continue
		}
		if step.Status != domain.StepStatusRejected && step.Status != domain.StepStatusCompleted {
			continue
		}
		item := planner.RecentStep{
			StepID:  step.StepID,
			Action:  step.Action,
			Target:  step.Target,
			Outcome: step.Status,
		}
		if step.Status == domain.StepStatusRejected {
			item.ReasonCode = step.ReasonCode
			item.ReasonZh = step.ReasonZh
		}
		if step.Receipt != nil {
			item.ReceiptStatus = step.Receipt.Status
		}
		recent = append(recent, item)
	}
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}
	remaining := run.Scope.MaxSteps - len(run.Approvals)
	if remaining < 0 {
		remaining = 0
	}
	return planner.PlanInput{
		RunID:            run.ID,
		EngagementID:     run.EngagementID,
		Allowlist:        append([]string(nil), run.Scope.Allowlist...),
		WindowStart:      run.Scope.Window.Start.UTC().Format(time.RFC3339),
		WindowEnd:        run.Scope.Window.End.UTC().Format(time.RFC3339),
		MaxSteps:         run.Scope.MaxSteps,
		ApprovedSteps:    len(run.Approvals),
		RemainingSteps:   remaining,
		Recent:           recent,
		Retest:           hint,
		AvailableActions: append([]string(nil), availableActions...),
	}
}

func (e *Engine) planRun(runID, hintStepID string) {
	lock := e.planLock(runID)
	lock.Lock()
	defer lock.Unlock()
	runCtx := e.svc.RunContext(runID)
	if runCtx.Err() != nil {
		return
	}
	run, err := e.svc.LoadRun(context.Background(), runID)
	if err != nil {
		e.logger.Warn("规划前读取运行失败", "run_id", runID, "error", err)
		return
	}
	if run.Stopped {
		return
	}
	var hint *planner.RetestHint
	if hintStepID != "" {
		if !canRetest(run, hintStepID) {
			return
		}
		step := run.Steps[hintStepID]
		hint = &planner.RetestHint{
			StepID:     step.StepID,
			Action:     step.Action,
			Target:     step.Target,
			ReasonCode: step.ReasonCode,
			ReasonZh:   step.ReasonZh,
		}
		if step.Receipt != nil {
			hint.ReceiptStatus = step.Receipt.Status
		}
	}
	input := buildPlanInput(run, hint, e.availableActions())
	suggestions, err := e.planner.Draft(runCtx, input)
	if err != nil {
		if runCtx.Err() == nil {
			e.logger.Warn("规划子代理执行失败", "run_id", runID, "error", err)
		}
		return
	}
	if runCtx.Err() != nil {
		return
	}
	revision := ""
	if hint != nil {
		revision = hint.StepID
	}
	for _, suggestion := range suggestions {
		if runCtx.Err() != nil {
			return
		}
		_, err := e.svc.ProposeStep(context.Background(), ProposeStepInput{
			RunID:           runID,
			Agent:           "planner",
			Action:          suggestion.Action,
			Target:          suggestion.Target,
			Rationale:       suggestion.Rationale,
			ExpectedSignals: suggestion.ExpectedSignals,
			RevisesStepID:   revision,
		})
		if err != nil {
			if errors.Is(err, ErrRunStopped) || errors.Is(err, ErrKillSwitchActive) {
				return
			}
			e.logger.Warn("步骤提案写入失败", "run_id", runID, "error", err)
		}
	}
}

func (e *Engine) executeStep(runID, stepID string) {
	runCtx := e.svc.RunContext(runID)
	if runCtx.Err() != nil {
		return
	}
	run, err := e.svc.LoadRun(context.Background(), runID)
	if err != nil {
		e.logger.Warn("执行前读取运行失败", "run_id", runID, "step_id", stepID, "error", err)
		return
	}
	if run.Stopped {
		return
	}
	step, exists := run.Steps[stepID]
	if !exists || step.Status != domain.StepStatusApproved {
		return
	}
	if !policy.WithinWindow(run.Scope.Window, e.now()) {
		if err := e.svc.RejectBeforeExecution(context.Background(), runID, stepID); err != nil {
			e.logger.Warn("执行前复核拒绝步骤失败", "run_id", runID, "step_id", stepID, "error", err)
		}
		return
	}
	// 利用类步骤门禁：未启用自动确认时一律拒绝（fail-closed），拒绝事件会触发自适应复测
	if e.mode == ExecModeReal && e.registry != nil && !e.autoConfirmExploit {
		if class, ok := e.registry.ClassOf(step.Action); ok && class == toolbox.ClassExploit {
			if err := e.svc.RejectApprovedStep(context.Background(), runID, stepID, domain.ReasonConfirmationRequired, "利用类步骤需要人工确认：未启用自动确认（exploitation.auto_confirm=false），拒绝执行"); err != nil {
				e.logger.Warn("利用类步骤确认拒绝失败", "run_id", runID, "step_id", stepID, "error", err)
			}
			return
		}
	}
	method, path, body, ok := runners.DeriveRequest(step.Action, step.Target)
	if !ok {
		// 真实执行模式：非基线能力使用 EXEC 规范串参与归因签名
		method, path, body = "EXEC", "/"+step.Action, nil
	}
	execCtx, cancel := context.WithTimeout(runCtx, e.execTimeout)
	defer cancel()
	receipt, err := e.executor.Execute(execCtx, runners.ApprovedStep{
		RunID:  runID,
		StepID: stepID,
		Action: step.Action,
		Target: step.Target,
		Method: method,
		Path:   path,
		Body:   body,
	})
	if err != nil {
		if runCtx.Err() != nil {
			return
		}
		e.logger.Warn("执行器执行失败", "run_id", runID, "step_id", stepID, "error", err)
		return
	}
	if runCtx.Err() != nil {
		return
	}
	if receipt.Provisioned {
		if err := e.svc.ProvisionedToolbox(context.Background(), ProvisionedToolboxInput{
			RunID:  runID,
			Tool:   receipt.Tool,
			Method: receipt.ProvisionMethod,
			Prefix: e.provisionerFor(runID).Prefix,
		}); err != nil {
			e.logger.Warn("写入工具安装台账失败", "run_id", runID, "step_id", stepID, "tool", receipt.Tool, "error", err)
		}
	}
	if err := e.svc.CompleteStep(context.Background(), CompleteStepInput{
		RunID:  runID,
		StepID: stepID,
		Receipt: domain.Receipt{
			Status:          receipt.Status,
			ElapsedMS:       receipt.ElapsedMS,
			Simulated:       receipt.Simulated,
			Tool:            receipt.Tool,
			Capability:      receipt.Capability,
			ExitCode:        receipt.ExitCode,
			ArtifactPath:    receipt.ArtifactPath,
			OutputHash:      receipt.OutputHash,
			OutputBytes:     receipt.OutputBytes,
			Provisioned:     receipt.Provisioned,
			ProvisionMethod: receipt.ProvisionMethod,
			ErrorZh:         receipt.ErrorZh,
		},
	}); err != nil {
		e.logger.Warn("写入步骤完成事件失败", "run_id", runID, "step_id", stepID, "error", err)
	}
}

func (e *Engine) TriggerPlan(ctx context.Context, runID string) error {
	if e.planner == nil {
		return invalidf("规划子代理未配置")
	}
	run, err := e.svc.LoadRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Stopped {
		return fmt.Errorf("%w：%s", ErrRunStopped, runID)
	}
	e.schedulePlan(runID, "")
	return nil
}

func (e *Engine) Shutdown(ctx context.Context) error {
	e.mu.Lock()
	if !e.started || e.shuttingDown {
		e.mu.Unlock()
		return nil
	}
	e.shuttingDown = true
	cancelSub := e.cancelSub
	consumerDone := e.consumerDone
	e.mu.Unlock()
	if _, err := e.svc.StopActiveRuns(context.Background(), domain.StopReasonShutdown); err != nil {
		e.logger.Warn("停机时终止活跃运行失败", "error", err)
	}
	e.svc.mu.Lock()
	e.svc.rootCancel()
	e.svc.mu.Unlock()
	workerDone := make(chan struct{})
	go func() {
		e.wg.Wait()
		close(workerDone)
	}()
	select {
	case <-workerDone:
	case <-ctx.Done():
		return fmt.Errorf("等待后台任务结束超时：%w", ctx.Err())
	}
	// 兜底清理：任何残留的临时工具前缀
	e.provisionersMu.Lock()
	provisioners := e.provisioners
	e.provisioners = make(map[string]*toolbox.Provisioner)
	e.provisionersMu.Unlock()
	for runID, provisioner := range provisioners {
		if err := provisioner.Cleanup(context.Background()); err != nil {
			e.logger.Warn("停机兜底清理临时工具前缀失败", "run_id", runID, "error", err)
		}
	}
	cancelSub()
	select {
	case <-consumerDone:
	case <-ctx.Done():
		return fmt.Errorf("等待事件消费结束超时：%w", ctx.Err())
	}
	return nil
}
