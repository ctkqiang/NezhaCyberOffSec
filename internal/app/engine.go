package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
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
	autoProvision      bool
	autoConfirmExploit bool
	isRoot             bool

	provisionersMu sync.Mutex
	provisioners   map[string]*toolbox.Provisioner
	toolPrefixBase string

	continueMu      sync.Mutex
	continuePending map[string]bool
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
		autoProvision:      opts.AutoProvision,
		autoConfirmExploit: opts.AutoConfirmExploit,
		isRoot:             isRoot,

		provisioners:   make(map[string]*toolbox.Provisioner),
		toolPrefixBase: opts.ToolPrefixBase,

		continuePending: make(map[string]bool),
	}
	if mode == ExecModeReal {
		commandExecutor := runners.NewCommandExecutor(registry, nil, inventory, opts.Secret, opts.ArtifactDir)
		commandExecutor.ProvisionerFor = e.provisionerFor
		commandExecutor.Timeout = execTimeout
		commandExecutor.Wordlist = opts.Wordlist
		commandExecutor.AllowProvision = opts.AutoProvision
		commandExecutor.IsRoot = isRoot
		commandExecutor.Now = now
		commandExecutor.OnStart = func(info runners.StartInfo) {
			if err := e.svc.BeginExecution(context.Background(), BeginExecutionInput{
				RunID:      info.RunID,
				StepID:     info.StepID,
				Tool:       info.Tool,
				Capability: info.Capability,
				Target:     info.Target,
				Argv:       info.Argv,
			}); err != nil {
				e.logger.Warn("写入步骤执行开始事件失败", "run_id", info.RunID, "step_id", info.StepID, "error", err)
			}
		}
		commandExecutor.OnOutput = func(runID, stepID string, seq int, chunk []byte) {
			if err := e.svc.AppendStepOutput(context.Background(), AppendOutputInput{
				RunID:  runID,
				StepID: stepID,
				Seq:    seq,
				Chunk:  string(chunk),
			}); err != nil {
				e.logger.Warn("写入步骤输出分块事件失败", "run_id", runID, "step_id", stepID, "error", err)
			}
		}
		commandExecutor.OnProvision = func(runID, tool, method, pkg string) {
			if err := e.svc.BeginProvisioning(context.Background(), BeginProvisioningInput{
				RunID:  runID,
				Tool:   tool,
				Method: method,
				Pkg:    pkg,
			}); err != nil {
				e.logger.Warn("写入工具安装开始事件失败", "run_id", runID, "tool", tool, "error", err)
			}
		}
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
	// 崩溃/重启恢复必须先于历史重放：把残留的「已批准未完成」步骤作废（fail-closed，
	// 避免僵尸步骤），随后重放时这些拒绝事件自然进入投影与时间线。
	if orphaned, err := e.svc.RejectOrphanApprovedSteps(ctx); err != nil {
		e.logger.Warn("启动恢复：作废孤儿步骤失败", "error", err)
	} else if orphaned > 0 {
		e.logger.Warn("启动恢复：已作废未完成的执行", "count", orphaned)
	}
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
		case domain.ReasonOutsideTimeWindow:
			// 时间窗过期后任何新提案都会被同样拒绝，停止无意义的复测风暴
			return
		}
		e.schedulePlan(runID, payload.StepID)
		if run, loadErr := e.svc.LoadRun(context.Background(), runID); loadErr == nil && !canRetest(run, payload.StepID) {
			e.maybeContinueRun(runID)
		}
	case domain.EventStepCompleted:
		var payload domain.StepCompleted
		if err := decodePayload(ev.Payload, &payload); err != nil {
			e.logger.Warn("解析步骤完成事件失败", "run_id", runID, "error", err)
			return
		}
		e.correlate(runID, payload.StepID)
		if payload.Receipt.Status != "ok" {
			// 失败：先走自适应复测链；复测不可行（深度/次数上限）时再续测下一轮。
			// 单次错误绝不意味着停止。
			e.schedulePlan(runID, payload.StepID)
			if run, loadErr := e.svc.LoadRun(context.Background(), runID); loadErr == nil && !canRetest(run, payload.StepID) {
				e.maybeContinueRun(runID)
			}
			return
		}
		// 成功：本批次若无在途步骤，规划下一轮测试（渗透测试持续推进）。
		e.maybeContinueRun(runID)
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
	foundTools := e.inventory.ListTools()
	tools := make([]domain.ToolboxTool, 0, len(foundTools))
	for _, found := range foundTools {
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
// 真实模式下仅暴露当前工具清单可执行（或已启用自动安装且可安装）的能力，
// 并在未开启自动确认时排除 exploit 类能力，避免规划器持续提出必然被拒绝的动作。
func (e *Engine) availableActions() []string {
	if e.mode == ExecModeReal && e.registry != nil {
		available := make(map[string]bool)
		if e.inventory != nil {
			for _, name := range e.inventory.AvailableCapabilities(e.registry, e.isRoot) {
				available[name] = true
			}
			if e.autoProvision {
				for _, name := range e.inventory.ProvisionableCapabilities(e.registry, e.isRoot) {
					available[name] = true
				}
			}
		}
		actions := make([]string, 0, len(available))
		for name := range available {
			if !e.autoConfirmExploit {
				if class, ok := e.registry.ClassOf(name); ok && class == toolbox.ClassExploit {
					continue
				}
			}
			actions = append(actions, name)
		}
		sort.Strings(actions)
		return actions
	}
	return append([]string(nil), planner.DefaultActions...)
}

// continueDebounce 是续测规划的防抖窗口：同批次的多条完成事件在窗口内合并为一次续测。
const continueDebounce = 400 * time.Millisecond

// maybeContinueRun 在一批步骤全部结束后规划下一轮测试（只要运行未停止、额度未耗尽、
// 且没有在途步骤）。步骤失败只影响当前步骤与复测链，绝不终止整个渗透测试。
// 使用防抖合并同批次的多条完成事件，避免一次批次触发多次冗余规划。
func (e *Engine) maybeContinueRun(runID string) {
	if e.planner == nil {
		return
	}
	run, err := e.svc.LoadRun(context.Background(), runID)
	if err != nil || run.Stopped {
		return
	}
	for _, stepID := range run.StepOrder {
		step := run.Steps[stepID]
		if step != nil && (step.Status == domain.StepStatusApproved || step.Status == domain.StepStatusProposed) {
			return // 还有在途步骤，等最后一步完成后再继续
		}
	}
	if run.Scope.MaxSteps > 0 && run.ApprovedCount() >= run.Scope.MaxSteps {
		return // 额度耗尽由闸门处理（继续提案会触发 quota_exhausted 终止）
	}
	e.continueMu.Lock()
	if e.continuePending[runID] {
		e.continueMu.Unlock()
		return
	}
	e.continuePending[runID] = true
	e.continueMu.Unlock()
	e.spawnWorker(func() {
		time.Sleep(continueDebounce)
		// 醒来后复查：期间可能又有新步骤进入在途状态，此时放弃本次续测
		run, loadErr := e.svc.LoadRun(context.Background(), runID)
		idle := loadErr == nil && !run.Stopped
		if idle {
			for _, stepID := range run.StepOrder {
				step := run.Steps[stepID]
				if step != nil && (step.Status == domain.StepStatusApproved || step.Status == domain.StepStatusProposed) {
					idle = false
					break
				}
			}
		}
		e.continueMu.Lock()
		delete(e.continuePending, runID)
		e.continueMu.Unlock()
		if idle {
			e.logger.Info("批次结束，调度下一轮测试规划", "run_id", runID)
			e.schedulePlan(runID, "")
		}
	})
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

func fillRecentEvidence(item *planner.RecentStep, step *domain.Step) {
	if step == nil {
		return
	}
	if step.Receipt != nil {
		item.ReceiptStatus = step.Receipt.Status
		item.ReceiptError = step.Receipt.ErrorZh
		item.Tool = step.Receipt.Tool
	}
	if step.Correlation != nil {
		item.CorrelationClassification = step.Correlation.Classification
		item.AlertCount = len(step.Correlation.AlertIDs)
	}
}

func stepKey(action, target string) string {
	return action + "\x00" + target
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
		fillRecentEvidence(&item, step)
		recent = append(recent, item)
	}
	for i, j := 0, len(recent)-1; i < j; i, j = i+1, j-1 {
		recent[i], recent[j] = recent[j], recent[i]
	}
	attempted := make([]planner.AttemptedStep, 0, 8)
	seenAttempts := make(map[string]bool)
	for i := len(run.StepOrder) - 1; i >= 0 && len(attempted) < 50; i-- {
		step := run.Steps[run.StepOrder[i]]
		if step == nil {
			continue
		}
		key := stepKey(step.Action, step.Target)
		if seenAttempts[key] {
			continue
		}
		seenAttempts[key] = true
		item := planner.AttemptedStep{
			Action:  step.Action,
			Target:  step.Target,
			Outcome: step.Status,
		}
		if step.Receipt != nil {
			item.ReceiptStatus = step.Receipt.Status
		}
		if step.Correlation != nil {
			item.CorrelationClassification = step.Correlation.Classification
		}
		attempted = append(attempted, item)
	}
	for i, j := 0, len(attempted)-1; i < j; i, j = i+1, j-1 {
		attempted[i], attempted[j] = attempted[j], attempted[i]
	}
	gaps := make([]planner.GapHint, 0, 4)
	for i := len(run.StepOrder) - 1; i >= 0 && len(gaps) < 10; i-- {
		step := run.Steps[run.StepOrder[i]]
		if step == nil || step.Status != domain.StepStatusCompleted || step.Correlation == nil {
			continue
		}
		if step.Correlation.Classification != domain.ClassificationMissed && step.Correlation.Classification != domain.ClassificationNoisy {
			continue
		}
		gaps = append(gaps, planner.GapHint{
			StepID:         step.StepID,
			Action:         step.Action,
			Target:         step.Target,
			Classification: step.Correlation.Classification,
			AlertCount:     len(step.Correlation.AlertIDs),
		})
	}
	for i, j := 0, len(gaps)-1; i < j; i, j = i+1, j-1 {
		gaps[i], gaps[j] = gaps[j], gaps[i]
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
		Attempted:        attempted,
		Gaps:             gaps,
		AvailableActions: append([]string(nil), availableActions...),
	}
}

func buildRetestHint(step *domain.Step) *planner.RetestHint {
	if step == nil {
		return nil
	}
	hint := &planner.RetestHint{
		StepID:     step.StepID,
		Action:     step.Action,
		Target:     step.Target,
		ReasonCode: step.ReasonCode,
		ReasonZh:   step.ReasonZh,
	}
	if step.Receipt != nil {
		hint.ReceiptStatus = step.Receipt.Status
		hint.ReceiptError = step.Receipt.ErrorZh
		hint.Tool = step.Receipt.Tool
	}
	if step.Correlation != nil {
		hint.CorrelationClassification = step.Correlation.Classification
		hint.AlertCount = len(step.Correlation.AlertIDs)
	}
	return hint
}

func (e *Engine) planRun(runID, hintStepID string) {
	lock := e.planLock(runID)
	lock.Lock()
	defer lock.Unlock()
	defer func() {
		e.continueMu.Lock()
		delete(e.continuePending, runID)
		e.continueMu.Unlock()
	}()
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
		hint = buildRetestHint(run.Steps[hintStepID])
	}
	input := buildPlanInput(run, hint, e.availableActions())
	suggestions, err := e.planner.Draft(runCtx, input)
	if err != nil {
		if runCtx.Err() == nil {
			e.logger.Warn("规划子代理执行失败", "run_id", runID, "error", err)
			if recordErr := e.svc.RecordPlannerFailure(context.Background(), RecordPlannerFailureInput{RunID: runID, ErrorZh: err.Error()}); recordErr != nil {
				e.logger.Warn("写入规划失败事件失败", "run_id", runID, "error", recordErr)
			}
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
	seenPairs := make(map[string]bool)
	if hint == nil {
		for _, stepID := range run.StepOrder {
			step := run.Steps[stepID]
			if step != nil {
				seenPairs[stepKey(step.Action, step.Target)] = true
			}
		}
	}
	for _, suggestion := range suggestions {
		if runCtx.Err() != nil {
			return
		}
		key := stepKey(suggestion.Action, suggestion.Target)
		if hint == nil && seenPairs[key] {
			e.logger.Info("跳过重复的自动提案", "run_id", runID, "action", suggestion.Action, "target", suggestion.Target)
			continue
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
			continue
		}
		if hint == nil {
			seenPairs[key] = true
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
		// 硬错误也必须入账并触发复测，绝不让步骤永远停在「已批准」
		if rejectErr := e.svc.RejectApprovedStep(context.Background(), runID, stepID, domain.ReasonExecutorError, "执行器错误："+err.Error()); rejectErr != nil {
			e.logger.Warn("执行器错误拒绝步骤失败", "run_id", runID, "step_id", stepID, "error", rejectErr)
		}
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
