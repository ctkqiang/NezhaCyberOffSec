package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"
	"unicode"

	"nezha_cyber_offsec/internal/agents/planner"
	"nezha_cyber_offsec/internal/bus"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/runners"
)

var testBase = time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock(start time.Time) *testClock {
	return &testClock{now: start}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) Advance(delta time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(delta)
}

func (c *testClock) Set(value time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = value
}

type idGenerator struct {
	mu     sync.Mutex
	counts map[string]int
}

func newIDGenerator() *idGenerator {
	return &idGenerator{counts: make(map[string]int)}
}

func (g *idGenerator) Next(prefix string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.counts[prefix]++
	return fmt.Sprintf("%s-%d", prefix, g.counts[prefix])
}

type scriptPlanner struct {
	mu     sync.Mutex
	calls  []planner.PlanInput
	script func(call int, input planner.PlanInput) ([]planner.Suggestion, error)
}

func (p *scriptPlanner) Draft(ctx context.Context, input planner.PlanInput) ([]planner.Suggestion, error) {
	p.mu.Lock()
	index := len(p.calls)
	p.calls = append(p.calls, input)
	script := p.script
	p.mu.Unlock()
	if script == nil {
		return nil, nil
	}
	return script(index, input)
}

func (p *scriptPlanner) Calls() []planner.PlanInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	copied := make([]planner.PlanInput, len(p.calls))
	copy(copied, p.calls)
	return copied
}

type scriptExecutor struct {
	mu       sync.Mutex
	calls    []runners.ApprovedStep
	contexts []context.Context
	respond  func(ctx context.Context, step runners.ApprovedStep, call int) (runners.Receipt, error)
}

func (e *scriptExecutor) Execute(ctx context.Context, step runners.ApprovedStep) (runners.Receipt, error) {
	e.mu.Lock()
	index := len(e.calls)
	e.calls = append(e.calls, step)
	e.contexts = append(e.contexts, ctx)
	respond := e.respond
	e.mu.Unlock()
	if respond == nil {
		elapsed := int64(12)
		switch step.Action {
		case domain.ActionDNSBaseline:
			elapsed = 4
		case domain.ActionTLSBaseline:
			elapsed = 7
		}
		return runners.Receipt{Status: "ok", ElapsedMS: elapsed, Simulated: true}, nil
	}
	return respond(ctx, step, index)
}

func (e *scriptExecutor) Calls() []runners.ApprovedStep {
	e.mu.Lock()
	defer e.mu.Unlock()
	copied := make([]runners.ApprovedStep, len(e.calls))
	copy(copied, e.calls)
	return copied
}

type harnessOptions struct {
	store             eventstore.Store
	startEngine       bool
	serviceDefaults   func(*ServiceOptions)
	engineOptions     func(*EngineOptions)
	correlationWindow time.Duration
	plannerScript     func(call int, input planner.PlanInput) ([]planner.Suggestion, error)
	executorRespond   func(ctx context.Context, step runners.ApprovedStep, call int) (runners.Receipt, error)
}

type testHarness struct {
	clock    *testClock
	ids      *idGenerator
	store    eventstore.Store
	bus      *bus.Bus
	svc      *Service
	engine   *Engine
	planner  *scriptPlanner
	executor *scriptExecutor
}

func newTestHarness(t *testing.T, opts harnessOptions) *testHarness {
	t.Helper()
	clock := newTestClock(testBase)
	ids := newIDGenerator()
	store := opts.store
	if store == nil {
		store = eventstore.NewMemoryStore()
	}
	eventBus := bus.New()
	svcOpts := ServiceOptions{
		Store:                    store,
		Bus:                      eventBus,
		Now:                      clock.Now,
		NewID:                    ids.Next,
		DefaultMaxSteps:          30,
		DefaultMaxStepsPerMinute: 5,
	}
	if opts.serviceDefaults != nil {
		opts.serviceDefaults(&svcOpts)
	}
	svc := NewService(svcOpts)
	plannerStub := &scriptPlanner{script: opts.plannerScript}
	executorStub := &scriptExecutor{respond: opts.executorRespond}
	window := opts.correlationWindow
	if window <= 0 {
		window = 2 * time.Minute
	}
	engineOpts := EngineOptions{
		Service:           svc,
		Bus:               eventBus,
		Planner:           plannerStub,
		Executor:          executorStub,
		CorrelationWindow: window,
		Now:               clock.Now,
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	if opts.engineOptions != nil {
		opts.engineOptions(&engineOpts)
	}
	engine := NewEngine(engineOpts)
	if opts.startEngine {
		if err := engine.Start(context.Background()); err != nil {
			t.Fatalf("启动引擎失败：%v", err)
		}
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := engine.Shutdown(ctx); err != nil {
			t.Errorf("关闭引擎失败：%v", err)
		}
	})
	return &testHarness{
		clock:    clock,
		ids:      ids,
		store:    store,
		bus:      eventBus,
		svc:      svc,
		engine:   engine,
		planner:  plannerStub,
		executor: executorStub,
	}
}

func openSQLiteTestStore(t *testing.T) eventstore.Store {
	t.Helper()
	store, err := eventstore.OpenSQLite(filepath.Join(t.TempDir(), "events.db"))
	if err != nil {
		t.Fatalf("打开 SQLite 失败：%v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("关闭 SQLite 失败：%v", err)
		}
	})
	return store
}

func waitFor(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("等待超时：%s", desc)
}

func validCreateInput() CreateRunInput {
	return CreateRunInput{
		EngagementID:      "eng-001",
		Allowlist:         []string{"example.com", "*.example.org", "10.0.0.0/8"},
		WindowStart:       testBase.Add(-time.Hour),
		WindowEnd:         testBase.Add(2 * time.Hour),
		OwnershipVerified: true,
		MaxSteps:          10,
		MaxStepsPerMinute: 5,
	}
}

func validProposal(runID string) ProposeStepInput {
	return ProposeStepInput{
		RunID:           runID,
		Agent:           "planner",
		Action:          domain.ActionHTTPBaseline,
		Target:          "example.com",
		Rationale:       "核验授权目标的 HTTP 基线响应",
		ExpectedSignals: []string{"基线状态码", "响应头"},
	}
}

func mustCreateRun(t *testing.T, h *testHarness, input CreateRunInput) *domain.Run {
	t.Helper()
	run, err := h.svc.CreateRun(context.Background(), input)
	if err != nil {
		t.Fatalf("创建运行失败：%v", err)
	}
	return run
}

func mustPropose(t *testing.T, h *testHarness, input ProposeStepInput) *domain.Step {
	t.Helper()
	step, err := h.svc.ProposeStep(context.Background(), input)
	if err != nil {
		t.Fatalf("提出步骤失败：%v", err)
	}
	return step
}

func mustApprove(t *testing.T, h *testHarness, runID, stepID string) *domain.Step {
	t.Helper()
	step, err := h.svc.ApproveStep(context.Background(), runID, stepID)
	if err != nil {
		t.Fatalf("批准步骤失败：%v", err)
	}
	return step
}

func mustComplete(t *testing.T, h *testHarness, runID, stepID string) {
	t.Helper()
	err := h.svc.CompleteStep(context.Background(), CompleteStepInput{
		RunID:  runID,
		StepID: stepID,
		Receipt: domain.Receipt{
			Status:    "ok",
			ElapsedMS: 12,
			Simulated: true,
		},
	})
	if err != nil {
		t.Fatalf("完成步骤失败：%v", err)
	}
}

func addCompletedStep(t *testing.T, h *testHarness, runID, action, target string) *domain.Step {
	t.Helper()
	input := validProposal(runID)
	input.Action = action
	input.Target = target
	step := mustPropose(t, h, input)
	approved := mustApprove(t, h, runID, step.StepID)
	if approved.Status != domain.StepStatusApproved {
		t.Fatalf("步骤未获批准：%s（%s）", approved.Status, approved.ReasonCode)
	}
	mustComplete(t, h, runID, step.StepID)
	run, err := h.svc.LoadRun(context.Background(), runID)
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	return run.Steps[step.StepID]
}

func loadRun(t *testing.T, h *testHarness, runID string) *domain.Run {
	t.Helper()
	run, err := h.svc.LoadRun(context.Background(), runID)
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	return run
}

func runEvents(t *testing.T, store eventstore.Store, runID string) []eventstore.Event {
	t.Helper()
	events, err := store.Load(context.Background(), domain.StreamRunPrefix+runID)
	if err != nil {
		t.Fatalf("读取运行事件失败：%v", err)
	}
	return events
}

func allEvents(t *testing.T, store eventstore.Store) []eventstore.Event {
	t.Helper()
	events, err := store.LoadAll(context.Background())
	if err != nil {
		t.Fatalf("读取全部事件失败：%v", err)
	}
	return events
}

func eventTypes(events []eventstore.Event) []string {
	types := make([]string, 0, len(events))
	for _, ev := range events {
		types = append(types, ev.Type)
	}
	return types
}

func countType(events []eventstore.Event, eventType string) int {
	count := 0
	for _, ev := range events {
		if ev.Type == eventType {
			count++
		}
	}
	return count
}

func eventPayload(t *testing.T, ev eventstore.Event, target any) {
	t.Helper()
	if err := json.Unmarshal(ev.Payload, target); err != nil {
		t.Fatalf("解析事件载荷失败（%s）：%v", ev.Type, err)
	}
}

func containsChinese(value string) bool {
	for _, r := range value {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func stepsWithStatus(run *domain.Run, status string) []*domain.Step {
	steps := make([]*domain.Step, 0)
	for _, stepID := range run.StepOrder {
		step := run.Steps[stepID]
		if step != nil && step.Status == status {
			steps = append(steps, step)
		}
	}
	return steps
}

func findStepByAction(run *domain.Run, action string) *domain.Step {
	for _, stepID := range run.StepOrder {
		step := run.Steps[stepID]
		if step != nil && step.Action == action {
			return step
		}
	}
	return nil
}

func retestDepthOf(run *domain.Run, stepID string) int {
	depth := 0
	current := run.Steps[stepID]
	for current != nil && current.RevisesStepID != "" {
		depth++
		current = run.Steps[current.RevisesStepID]
	}
	return depth
}
