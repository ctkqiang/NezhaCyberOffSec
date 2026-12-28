package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	"nezha_cyber_offsec/internal/agents/planner"
	"nezha_cyber_offsec/internal/app"
	"nezha_cyber_offsec/internal/bus"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/grpcapi"
	pb "nezha_cyber_offsec/internal/grpcapi/pb"
	"nezha_cyber_offsec/internal/httpapi"
	"nezha_cyber_offsec/internal/projections"
	"nezha_cyber_offsec/internal/runners"
)

var httpNow = time.Date(2026, 8, 1, 10, 0, 0, 0, time.UTC)

type fakePlanner struct {
	mu     sync.Mutex
	calls  []planner.PlanInput
	script func(call int, input planner.PlanInput) ([]planner.Suggestion, error)
}

func (p *fakePlanner) Draft(ctx context.Context, input planner.PlanInput) ([]planner.Suggestion, error) {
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

func (p *fakePlanner) callsSnapshot() []planner.PlanInput {
	p.mu.Lock()
	defer p.mu.Unlock()
	copied := make([]planner.PlanInput, len(p.calls))
	copy(copied, p.calls)
	return copied
}

type httpIDGenerator struct {
	mu     sync.Mutex
	counts map[string]int
}

func (g *httpIDGenerator) Next(prefix string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.counts == nil {
		g.counts = make(map[string]int)
	}
	g.counts[prefix]++
	return fmt.Sprintf("%s-%d", prefix, g.counts[prefix])
}

type httpHarness struct {
	server  *httptest.Server
	engine  *app.Engine
	service *app.Service
	planner *fakePlanner
	client  *http.Client
}

func defaultPlannerScript(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
	if call != 0 {
		return nil, nil
	}
	return []planner.Suggestion{
		{
			Action:          domain.ActionHTTPBaseline,
			Target:          "example.com",
			Rationale:       "核验授权目标的 HTTP 基线响应",
			ExpectedSignals: []string{"基线状态码", "响应头"},
		},
		{
			Action:          domain.ActionDNSBaseline,
			Target:          "api.example.org",
			Rationale:       "核验授权目标的 DNS 解析基线",
			ExpectedSignals: []string{"解析记录"},
		},
		{
			Action:          domain.ActionTLSBaseline,
			Target:          "10.0.0.5",
			Rationale:       "核验授权目标的 TLS 握手基线",
			ExpectedSignals: []string{"证书有效期"},
		},
	}, nil
}

func newHTTPHarness(t *testing.T, script func(call int, input planner.PlanInput) ([]planner.Suggestion, error)) *httpHarness {
	t.Helper()
	now := func() time.Time { return httpNow }
	store := eventstore.NewMemoryStore()
	eventBus := bus.New()
	registry := projections.NewRegistry()
	ids := &httpIDGenerator{}
	service := app.NewService(app.ServiceOptions{
		Store:                    store,
		Bus:                      eventBus,
		Now:                      now,
		NewID:                    ids.Next,
		DefaultMaxSteps:          30,
		DefaultMaxStepsPerMinute: 5,
	})
	if script == nil {
		script = defaultPlannerScript
	}
	fake := &fakePlanner{script: script}
	executor := runners.NewStubExecutor([]byte("http-integration-test-secret"), now)
	engine := app.NewEngine(app.EngineOptions{
		Service:           service,
		Bus:               eventBus,
		Projections:       registry,
		Planner:           fake,
		Executor:          executor,
		CorrelationWindow: 2 * time.Minute,
		Now:               now,
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err := engine.Start(context.Background()); err != nil {
		t.Fatalf("启动引擎失败：%v", err)
	}
	grpcListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("监听测试 gRPC 端口失败：%v", err)
	}
	grpcServer := grpc.NewServer()
	grpcapi.Register(grpcServer, grpcapi.NewServer(engine))
	go func() {
		_ = grpcServer.Serve(grpcListener)
	}()
	conn, err := grpc.NewClient(grpcListener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		grpcServer.Stop()
		t.Fatalf("创建测试 gRPC 客户端失败：%v", err)
	}
	router, err := httpapi.NewRouter(pb.NewEngineClient(conn))
	if err != nil {
		conn.Close()
		grpcServer.Stop()
		t.Fatalf("创建 HTTP 路由失败：%v", err)
	}
	server := httptest.NewServer(router)
	t.Cleanup(func() {
		server.Close()
		conn.Close()
		grpcServer.Stop()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := engine.Shutdown(ctx); err != nil {
			t.Errorf("关闭引擎失败：%v", err)
		}
		eventBus.Close()
		if err := store.Close(); err != nil {
			t.Errorf("关闭事件存储失败：%v", err)
		}
	})
	return &httpHarness{
		server:  server,
		engine:  engine,
		service: service,
		planner: fake,
		client:  server.Client(),
	}
}

type apiEnvelope struct {
	OK      bool            `json:"ok"`
	Code    string          `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data"`
}

func hasChinese(text string) bool {
	for _, r := range text {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func doRequest(t *testing.T, client *http.Client, method, target string, body []byte) (int, http.Header, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, target, reader)
	if err != nil {
		t.Fatalf("构造请求失败：%v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("发送请求失败：%v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("读取响应失败：%v", err)
	}
	return resp.StatusCode, resp.Header, raw
}

func decodeEnvelope(t *testing.T, raw []byte) apiEnvelope {
	t.Helper()
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("响应不是合法 JSON：%v，原文：%s", err, raw)
	}
	return env
}

func callAPI(t *testing.T, h *httpHarness, method, path string, payload any) (int, apiEnvelope) {
	t.Helper()
	var body []byte
	if payload != nil {
		switch typed := payload.(type) {
		case []byte:
			body = typed
		case string:
			body = []byte(typed)
		default:
			encoded, err := json.Marshal(payload)
			if err != nil {
				t.Fatalf("序列化请求体失败：%v", err)
			}
			body = encoded
		}
	}
	status, _, raw := doRequest(t, h.client, method, h.server.URL+path, body)
	return status, decodeEnvelope(t, raw)
}

func decodeData[T any](t *testing.T, env apiEnvelope) T {
	t.Helper()
	var out T
	if len(env.Data) == 0 {
		t.Fatalf("响应缺少 data 字段")
	}
	if err := json.Unmarshal(env.Data, &out); err != nil {
		t.Fatalf("解析响应 data 失败：%v，原始内容：%s", err, env.Data)
	}
	return out
}

func waitHTTP(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待超时：%s", desc)
}

type statusView struct {
	KillSwitchActive bool   `json:"kill_switch_active"`
	ActiveRuns       int    `json:"active_runs"`
	StatusZh         string `json:"status_zh"`
	Version          string `json:"version"`
}

type runView struct {
	RunID             string   `json:"run_id"`
	EngagementID      string   `json:"engagement_id"`
	Status            string   `json:"status"`
	StopReason        string   `json:"stop_reason"`
	CreatedAt         string   `json:"created_at"`
	StoppedAt         string   `json:"stopped_at"`
	Allowlist         []string `json:"allowlist"`
	WindowStart       string   `json:"window_start"`
	WindowEnd         string   `json:"window_end"`
	OwnershipVerified bool     `json:"ownership_verified"`
	MaxSteps          int      `json:"max_steps"`
	MaxStepsPerMinute int      `json:"max_steps_per_minute"`
	ApprovedSteps     int      `json:"approved_steps"`
	RejectedSteps     int      `json:"rejected_steps"`
	CompletedSteps    int      `json:"completed_steps"`
	ProposedSteps     int      `json:"proposed_steps"`
	DetectedSteps     int      `json:"detected_steps"`
	MissedSteps       int      `json:"missed_steps"`
	NoisySteps        int      `json:"noisy_steps"`
}

type stepView struct {
	StepID           string   `json:"step_id"`
	RunID            string   `json:"run_id"`
	ProposalID       string   `json:"proposal_id"`
	Agent            string   `json:"agent"`
	Action           string   `json:"action"`
	Target           string   `json:"target"`
	Rationale        string   `json:"rationale"`
	ExpectedSignals  []string `json:"expected_signals"`
	Status           string   `json:"status"`
	ProposedAt       string   `json:"proposed_at"`
	ApprovedAt       string   `json:"approved_at"`
	GateResult       string   `json:"gate_result"`
	GateSummaryJSON  string   `json:"gate_summary_json"`
	RejectedAt       string   `json:"rejected_at"`
	ReasonCode       string   `json:"reason_code"`
	ReasonZh         string   `json:"reason_zh"`
	CompletedAt      string   `json:"completed_at"`
	ReceiptStatus    string   `json:"receipt_status"`
	ReceiptElapsedMS int64    `json:"receipt_elapsed_ms"`
	ReceiptSimulated bool     `json:"receipt_simulated"`
	RevisesStepID    string   `json:"revises_step_id"`
	Classification   string   `json:"classification"`
	AlertIDs         []string `json:"alert_ids"`
	CorrelatedAt     string   `json:"correlated_at"`
	WindowStart      string   `json:"window_start"`
	WindowEnd        string   `json:"window_end"`
}

type stepsResponse struct {
	RunID      string     `json:"run_id"`
	RunStatus  string     `json:"run_status"`
	StopReason string     `json:"stop_reason"`
	Steps      []stepView `json:"steps"`
}

type coverageCounts struct {
	Detected         int `json:"detected"`
	Missed           int `json:"missed"`
	Noisy            int `json:"noisy"`
	Total            int `json:"total"`
	BackgroundAlerts int `json:"background_alerts"`
}

type runCoverage struct {
	RunID            string `json:"run_id"`
	Detected         int    `json:"detected"`
	Missed           int    `json:"missed"`
	Noisy            int    `json:"noisy"`
	Total            int    `json:"total"`
	BackgroundAlerts int    `json:"background_alerts"`
}

type coverageView struct {
	Overall coverageCounts `json:"overall"`
	Runs    []runCoverage  `json:"runs"`
}

type findingView struct {
	RunID          string     `json:"run_id"`
	StepID         string     `json:"step_id"`
	Action         string     `json:"action"`
	Target         string     `json:"target"`
	Rationale      string     `json:"rationale"`
	Classification string     `json:"classification"`
	AlertIDs       []string   `json:"alert_ids"`
	Window         timeWindow `json:"window"`
	CorrelatedAt   time.Time  `json:"correlated_at"`
	NoteZh         string     `json:"note_zh"`
}

type timeWindow struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type findingsResponse struct {
	RunID    string        `json:"run_id"`
	Findings []findingView `json:"findings"`
}

type timelineEventView struct {
	ID         string          `json:"id"`
	RunID      string          `json:"run_id"`
	Version    int64           `json:"version"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Payload    json.RawMessage `json:"payload"`
}

type timelineResponse struct {
	RunID  string              `json:"run_id"`
	Events []timelineEventView `json:"events"`
}

type telemetryResult struct {
	AlertID   string `json:"alert_id"`
	Duplicate bool   `json:"duplicate"`
	Message   string `json:"-"`
}

func createRunPayload(engagementID string) map[string]any {
	return map[string]any{
		"engagement_id":        engagementID,
		"allowlist":            []string{"example.com", "*.example.org", "10.0.0.0/8"},
		"window_start":         "2026-08-01T09:00:00Z",
		"window_end":           "2026-08-01T12:00:00Z",
		"ownership_verified":   true,
		"max_steps":            10,
		"max_steps_per_minute": 5,
	}
}

func createRunViaAPI(t *testing.T, h *httpHarness, engagementID string) runView {
	t.Helper()
	status, env := callAPI(t, h, http.MethodPost, "/api/v1/runs", createRunPayload(engagementID))
	if status != http.StatusOK || !env.OK {
		t.Fatalf("创建运行失败：状态 %d，响应 %+v", status, env)
	}
	created := decodeData[struct {
		Run runView `json:"run"`
	}](t, env)
	return created.Run
}

func fetchRun(t *testing.T, h *httpHarness, runID string) runView {
	t.Helper()
	status, env := callAPI(t, h, http.MethodGet, "/api/v1/runs/"+runID, nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取运行详情失败：状态 %d，响应 %+v", status, env)
	}
	detail := decodeData[struct {
		Run runView `json:"run"`
	}](t, env)
	return detail.Run
}

func fetchSteps(t *testing.T, h *httpHarness, runID string) stepsResponse {
	t.Helper()
	status, env := callAPI(t, h, http.MethodGet, "/api/v1/runs/"+runID+"/steps", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取步骤列表失败：状态 %d，响应 %+v", status, env)
	}
	return decodeData[stepsResponse](t, env)
}

func stepMap(steps []stepView) map[string]stepView {
	result := make(map[string]stepView, len(steps))
	for _, step := range steps {
		result[step.StepID] = step
	}
	return result
}

func waitStepClassification(t *testing.T, h *httpHarness, runID, stepID, classification string, alertIDs []string) stepView {
	t.Helper()
	var found stepView
	waitHTTP(t, 5*time.Second, "步骤 "+stepID+" 关联分类为 "+classification, func() bool {
		resp := fetchSteps(t, h, runID)
		step, ok := stepMap(resp.Steps)[stepID]
		if !ok || step.Classification != classification {
			return false
		}
		if len(step.AlertIDs) != len(alertIDs) {
			return false
		}
		for i := range alertIDs {
			if step.AlertIDs[i] != alertIDs[i] {
				return false
			}
		}
		found = step
		return true
	})
	return found
}

func importTelemetryViaAPI(t *testing.T, h *httpHarness, payload map[string]any) telemetryResult {
	t.Helper()
	status, env := callAPI(t, h, http.MethodPost, "/api/v1/telemetry", payload)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("导入遥测失败：状态 %d，响应 %+v", status, env)
	}
	result := decodeData[telemetryResult](t, env)
	result.Message = env.Message
	return result
}

func TestHTTPStatusStaticAndErrors(t *testing.T) {
	h := newHTTPHarness(t, nil)

	status, env := callAPI(t, h, http.MethodGet, "/api/v1/status", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取服务状态失败：状态 %d，响应 %+v", status, env)
	}
	if env.Message != "服务状态获取成功" || !hasChinese(env.Message) {
		t.Fatalf("服务状态响应文案错误：%q", env.Message)
	}
	statusData := decodeData[statusView](t, env)
	if statusData.KillSwitchActive || statusData.ActiveRuns != 0 || statusData.StatusZh != "运行中" || statusData.Version != "1.0.0" {
		t.Fatalf("服务状态数据错误：%+v", statusData)
	}

	code, headers, body := doRequest(t, h.client, http.MethodGet, h.server.URL+"/", nil)
	if code != http.StatusOK {
		t.Fatalf("根路径状态码错误：%d", code)
	}
	if !strings.Contains(headers.Get("Content-Type"), "text/html") {
		t.Fatalf("根路径内容类型错误：%s", headers.Get("Content-Type"))
	}
	if headers.Get("Cache-Control") != "no-cache" {
		t.Fatalf("入口页面缓存头错误：%s", headers.Get("Cache-Control"))
	}
	html := string(body)
	if !strings.Contains(html, `<div id="app">`) || !strings.Contains(html, "哪吒网络安全红队") {
		t.Fatalf("入口页面内容不完整：%s", html)
	}

	code, headers, body = doRequest(t, h.client, http.MethodGet, h.server.URL+"/runs/run-123", nil)
	if code != http.StatusOK || !strings.Contains(headers.Get("Content-Type"), "text/html") {
		t.Fatalf("前端路由回退失败：状态 %d，内容类型 %s", code, headers.Get("Content-Type"))
	}
	if !strings.Contains(string(body), `<div id="app">`) {
		t.Fatalf("前端路由回退未返回入口页面")
	}

	scriptPath := regexp.MustCompile(`src="(/assets/app-[0-9A-Za-z_-]+\.js)"`).FindStringSubmatch(html)
	if scriptPath == nil {
		t.Fatalf("入口页面缺少带内容哈希的脚本引用：%s", html)
	}
	stylePath := regexp.MustCompile(`href="(/assets/style-[0-9A-Za-z_-]+\.css)"`).FindStringSubmatch(html)
	if stylePath == nil {
		t.Fatalf("入口页面缺少带内容哈希的样式引用：%s", html)
	}

	code, headers, body = doRequest(t, h.client, http.MethodGet, h.server.URL+scriptPath[1], nil)
	if code != http.StatusOK {
		t.Fatalf("静态脚本获取失败：状态 %d，路径 %s", code, scriptPath[1])
	}
	if !strings.Contains(headers.Get("Cache-Control"), "immutable") {
		t.Fatalf("静态资源缓存头错误：%s", headers.Get("Cache-Control"))
	}
	if len(body) == 0 {
		t.Fatalf("静态脚本内容为空")
	}

	code, headers, body = doRequest(t, h.client, http.MethodGet, h.server.URL+stylePath[1], nil)
	if code != http.StatusOK || !strings.Contains(headers.Get("Cache-Control"), "immutable") || len(body) == 0 {
		t.Fatalf("静态样式获取失败：状态 %d，路径 %s，缓存头 %s", code, stylePath[1], headers.Get("Cache-Control"))
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/does-not-exist", nil)
	if status != http.StatusNotFound || env.OK || env.Code != "not_found" || env.Message != "接口不存在" {
		t.Fatalf("未知接口响应错误：状态 %d，响应 %+v", status, env)
	}

	for _, path := range []string{"/api/v1/runs", "/api/v1/telemetry", "/api/v1/kill-switch"} {
		status, env = callAPI(t, h, http.MethodPost, path, "{bad")
		if status != http.StatusBadRequest || env.OK || env.Code != "invalid_request" || env.Message != "请求体不是合法的 JSON" {
			t.Fatalf("非法 JSON 请求 %s 响应错误：状态 %d，响应 %+v", path, status, env)
		}
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/projections/unknown", nil)
	if status != http.StatusNotFound || env.Code != "not_found" || env.Message != "投影类型不存在，可选值为 timeline、findings、coverage" {
		t.Fatalf("未知投影响应错误：状态 %d，响应 %+v", status, env)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/runs/run-missing", nil)
	if status != http.StatusNotFound || env.Code != "not_found" || !hasChinese(env.Message) || !strings.Contains(env.Message, "运行不存在") {
		t.Fatalf("缺失运行响应错误：状态 %d，响应 %+v", status, env)
	}

	badStart := createRunPayload("eng-bad-start")
	badStart["window_start"] = "not-a-time"
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs", badStart)
	if status != http.StatusBadRequest || env.Code != "invalid_argument" || !strings.Contains(env.Message, "授权时间窗开始时间格式无效") {
		t.Fatalf("非法开始时间响应错误：状态 %d，响应 %+v", status, env)
	}

	badEnd := createRunPayload("eng-bad-end")
	badEnd["window_end"] = "2026-08-01 12:00:00"
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs", badEnd)
	if status != http.StatusBadRequest || env.Code != "invalid_argument" || !strings.Contains(env.Message, "授权时间窗结束时间格式无效") {
		t.Fatalf("非法结束时间响应错误：状态 %d，响应 %+v", status, env)
	}

	emptyScope := createRunPayload("eng-empty-scope")
	emptyScope["allowlist"] = []string{}
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs", emptyScope)
	if status != http.StatusBadRequest || env.Code != "invalid_argument" || !hasChinese(env.Message) {
		t.Fatalf("空允许列表响应错误：状态 %d，响应 %+v", status, env)
	}

	oversized := `{"message":"` + strings.Repeat("a", 2<<20) + `"}`
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/telemetry", oversized)
	if status != http.StatusBadRequest || env.Code != "invalid_request" || env.Message != "请求体不是合法的 JSON" {
		t.Fatalf("超大请求体响应错误：状态 %d，响应 %+v", status, env)
	}
}

func TestHTTPFullRunLifecycle(t *testing.T) {
	h := newHTTPHarness(t, nil)

	created := createRunViaAPI(t, h, "eng-http-001")
	if created.RunID != "run-1" || created.EngagementID != "eng-http-001" || created.Status != "active" {
		t.Fatalf("创建运行返回字段错误：%+v", created)
	}
	if created.MaxSteps != 10 || created.MaxStepsPerMinute != 5 || !created.OwnershipVerified {
		t.Fatalf("运行额度或所有权字段错误：%+v", created)
	}
	if created.WindowStart != "2026-08-01T09:00:00Z" || created.WindowEnd != "2026-08-01T12:00:00Z" || created.CreatedAt != "2026-08-01T10:00:00Z" {
		t.Fatalf("运行时间字段错误：%+v", created)
	}
	if len(created.Allowlist) != 3 || created.Allowlist[0] != "example.com" || created.Allowlist[1] != "*.example.org" || created.Allowlist[2] != "10.0.0.0/8" {
		t.Fatalf("运行允许列表错误：%+v", created.Allowlist)
	}

	var initialSteps []stepView
	waitHTTP(t, 5*time.Second, "三个基线步骤完成并关联为漏检", func() bool {
		resp := fetchSteps(t, h, "run-1")
		if len(resp.Steps) != 3 {
			return false
		}
		for _, step := range resp.Steps {
			if step.Status != domain.StepStatusCompleted || step.Classification != domain.ClassificationMissed {
				return false
			}
			if step.ReceiptStatus != "ok" || !step.ReceiptSimulated || step.GateResult != "approved" {
				return false
			}
		}
		initialSteps = resp.Steps
		return true
	})

	expectedOrder := []struct {
		stepID string
		action string
		target string
	}{
		{stepID: "step-1", action: domain.ActionHTTPBaseline, target: "example.com"},
		{stepID: "step-2", action: domain.ActionDNSBaseline, target: "api.example.org"},
		{stepID: "step-3", action: domain.ActionTLSBaseline, target: "10.0.0.5"},
	}
	byAction := make(map[string]stepView)
	for i, expected := range expectedOrder {
		step := initialSteps[i]
		if step.StepID != expected.stepID || step.Action != expected.action || step.Target != expected.target {
			t.Fatalf("第 %d 个步骤字段错误：%+v", i+1, step)
		}
		if step.RunID != "run-1" || step.Agent != "planner" || step.ProposalID == "" || step.Rationale == "" || len(step.ExpectedSignals) == 0 {
			t.Fatalf("步骤 %s 提案字段不完整：%+v", step.StepID, step)
		}
		if step.ProposedAt == "" || step.ApprovedAt == "" || step.CompletedAt == "" || step.CorrelatedAt == "" {
			t.Fatalf("步骤 %s 时间字段不完整：%+v", step.StepID, step)
		}
		if step.RevisesStepID != "" || step.ReasonCode != "" || step.RejectedAt != "" {
			t.Fatalf("步骤 %s 不应包含拒绝或修订信息：%+v", step.StepID, step)
		}
		if step.WindowStart != "2026-08-01T10:00:00Z" || step.WindowEnd != "2026-08-01T10:02:00Z" {
			t.Fatalf("步骤 %s 关联窗口错误：%s 至 %s", step.StepID, step.WindowStart, step.WindowEnd)
		}
		if step.ReceiptElapsedMS <= 0 {
			t.Fatalf("步骤 %s 桩回执耗时应大于 0：%d", step.StepID, step.ReceiptElapsedMS)
		}
		var gateSummary map[string]any
		if err := json.Unmarshal([]byte(step.GateSummaryJSON), &gateSummary); err != nil {
			t.Fatalf("步骤 %s 闸门摘要不是合法 JSON：%v", step.StepID, err)
		}
		if gateSummary["result"] != "approved" {
			t.Fatalf("步骤 %s 闸门结果错误：%v", step.StepID, gateSummary["result"])
		}
		if gateSummary["approved_count"] != float64(i+1) || gateSummary["approvals_last_minute"] != float64(i+1) {
			t.Fatalf("步骤 %s 闸门计数错误：%v", step.StepID, gateSummary)
		}
		if gateSummary["max_steps"] != float64(10) || gateSummary["max_steps_per_minute"] != float64(5) {
			t.Fatalf("步骤 %s 闸门额度字段错误：%v", step.StepID, gateSummary)
		}
		if gateSummary["checked_at"] != "2026-08-01T10:00:00Z" {
			t.Fatalf("步骤 %s 闸门检查时间错误：%v", step.StepID, gateSummary["checked_at"])
		}
		if len(step.AlertIDs) != 0 {
			t.Fatalf("步骤 %s 初始不应关联警报：%+v", step.StepID, step.AlertIDs)
		}
		byAction[step.Action] = step
	}

	plannerCalls := h.planner.callsSnapshot()
	if len(plannerCalls) != 1 {
		t.Fatalf("规划子代理调用次数错误：期望 1，实际 %d", len(plannerCalls))
	}
	firstInput := plannerCalls[0]
	if firstInput.RunID != "run-1" || firstInput.EngagementID != "eng-http-001" || firstInput.MaxSteps != 10 || firstInput.ApprovedSteps != 0 || firstInput.RemainingSteps != 10 || firstInput.Retest != nil {
		t.Fatalf("首次规划输入错误：%+v", firstInput)
	}
	if len(firstInput.Allowlist) != 3 || firstInput.WindowStart != "2026-08-01T09:00:00Z" || firstInput.WindowEnd != "2026-08-01T12:00:00Z" {
		t.Fatalf("首次规划范围字段错误：%+v", firstInput)
	}

	httpStep := byAction[domain.ActionHTTPBaseline]
	dnsStep := byAction[domain.ActionDNSBaseline]
	tlsStep := byAction[domain.ActionTLSBaseline]

	httpAlert := importTelemetryViaAPI(t, h, map[string]any{
		"run_id":      "run-1",
		"alert_id":    "alert-http-1",
		"step_id":     httpStep.StepID,
		"observed_at": "2026-08-01T10:00:30Z",
		"source":      "ids-http",
		"rule":        "baseline-response",
		"message":     "检测到基线 HTTP 请求",
	})
	if httpAlert.AlertID != "alert-http-1" || httpAlert.Duplicate || httpAlert.Message != "遥测警报已导入" {
		t.Fatalf("HTTP 遥测导入结果错误：%+v", httpAlert)
	}
	duplicateAlert := importTelemetryViaAPI(t, h, map[string]any{
		"run_id":      "run-1",
		"alert_id":    "alert-http-1",
		"step_id":     httpStep.StepID,
		"observed_at": "2026-08-01T10:00:30Z",
		"source":      "ids-http",
		"rule":        "baseline-response",
		"message":     "检测到基线 HTTP 请求",
	})
	if duplicateAlert.AlertID != "alert-http-1" || !duplicateAlert.Duplicate || duplicateAlert.Message != "警报已存在，忽略重复导入" {
		t.Fatalf("重复遥测导入结果错误：%+v", duplicateAlert)
	}
	waitStepClassification(t, h, "run-1", httpStep.StepID, domain.ClassificationDetected, []string{"alert-http-1"})

	importTelemetryViaAPI(t, h, map[string]any{
		"run_id":      "run-1",
		"alert_id":    "alert-dns-b",
		"step_id":     dnsStep.StepID,
		"observed_at": "2026-08-01T10:02:00Z",
		"source":      "ids-dns",
		"rule":        "dns-query-baseline",
		"message":     "DNS 解析命中警报 B",
	})
	importTelemetryViaAPI(t, h, map[string]any{
		"run_id":      "run-1",
		"alert_id":    "alert-dns-a",
		"step_id":     dnsStep.StepID,
		"observed_at": "2026-08-01T10:00:00Z",
		"source":      "ids-dns",
		"rule":        "dns-query-baseline",
		"message":     "DNS 解析命中警报 A",
	})
	waitStepClassification(t, h, "run-1", dnsStep.StepID, domain.ClassificationNoisy, []string{"alert-dns-a", "alert-dns-b"})

	backgroundAlert := importTelemetryViaAPI(t, h, map[string]any{
		"run_id":      "run-1",
		"alert_id":    "alert-bg-1",
		"step_id":     "",
		"observed_at": "2026-08-01T10:00:40Z",
		"source":      "ids-bg",
		"rule":        "background-noise",
		"message":     "背景告警",
	})
	if backgroundAlert.AlertID != "alert-bg-1" || backgroundAlert.Duplicate || backgroundAlert.Message != "遥测警报已导入" {
		t.Fatalf("背景遥测导入结果错误：%+v", backgroundAlert)
	}

	waitHTTP(t, 5*time.Second, "覆盖投影达到最终状态", func() bool {
		status, env := callAPI(t, h, http.MethodGet, "/api/v1/projections/coverage?run_id=run-1", nil)
		if status != http.StatusOK || !env.OK {
			return false
		}
		cov := decodeData[coverageView](t, env)
		want := coverageCounts{Detected: 1, Missed: 1, Noisy: 1, Total: 3, BackgroundAlerts: 1}
		if cov.Overall != want || len(cov.Runs) != 1 {
			return false
		}
		row := cov.Runs[0]
		return row.RunID == "run-1" && row.Detected == 1 && row.Missed == 1 && row.Noisy == 1 && row.Total == 3 && row.BackgroundAlerts == 1
	})

	status, env := callAPI(t, h, http.MethodGet, "/api/v1/projections/coverage", nil)
	if status != http.StatusOK || !env.OK || env.Message != "投影数据获取成功" {
		t.Fatalf("获取总体覆盖投影失败：状态 %d，响应 %+v", status, env)
	}
	allCoverage := decodeData[coverageView](t, env)
	if allCoverage.Overall != (coverageCounts{Detected: 1, Missed: 1, Noisy: 1, Total: 3, BackgroundAlerts: 1}) || len(allCoverage.Runs) != 1 || allCoverage.Runs[0].RunID != "run-1" {
		t.Fatalf("总体覆盖投影数据错误：%+v", allCoverage)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/projections/findings?run_id=run-1", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取发现投影失败：状态 %d，响应 %+v", status, env)
	}
	findingsRun := decodeData[findingsResponse](t, env)
	if findingsRun.RunID != "run-1" || len(findingsRun.Findings) != 2 {
		t.Fatalf("发现的运行投影数据错误：%+v", findingsRun)
	}
	noisyFinding := findingsRun.Findings[0]
	if noisyFinding.StepID != dnsStep.StepID || noisyFinding.Classification != domain.ClassificationNoisy || noisyFinding.Action != domain.ActionDNSBaseline || noisyFinding.Target != "api.example.org" || noisyFinding.Rationale != dnsStep.Rationale || noisyFinding.NoteZh != "命中多条关联警报（告警噪声）" {
		t.Fatalf("噪声发现字段错误：%+v", noisyFinding)
	}
	if len(noisyFinding.AlertIDs) != 2 || noisyFinding.AlertIDs[0] != "alert-dns-a" || noisyFinding.AlertIDs[1] != "alert-dns-b" {
		t.Fatalf("噪声发现警报列表错误：%+v", noisyFinding.AlertIDs)
	}
	if !noisyFinding.Window.Start.Equal(httpNow) || !noisyFinding.Window.End.Equal(httpNow.Add(2*time.Minute)) || !noisyFinding.CorrelatedAt.Equal(httpNow) {
		t.Fatalf("噪声发现关联时间字段错误：%+v", noisyFinding)
	}
	missedFinding := findingsRun.Findings[1]
	if missedFinding.StepID != tlsStep.StepID || missedFinding.Classification != domain.ClassificationMissed || missedFinding.Action != domain.ActionTLSBaseline || missedFinding.Target != "10.0.0.5" || missedFinding.Rationale != tlsStep.Rationale || missedFinding.NoteZh != "未检测到关联警报（检测缺口）" {
		t.Fatalf("漏检发现字段错误：%+v", missedFinding)
	}
	if missedFinding.AlertIDs == nil || len(missedFinding.AlertIDs) != 0 {
		t.Fatalf("漏检发现警报列表应为空数组：%#v", missedFinding.AlertIDs)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/projections/findings", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取总体发现投影失败：状态 %d，响应 %+v", status, env)
	}
	findingsAll := decodeData[findingsResponse](t, env)
	if findingsAll.RunID != "" || len(findingsAll.Findings) != 2 {
		t.Fatalf("总体发现投影数据错误：%+v", findingsAll)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/projections/timeline?run_id=run-1", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取时间线投影失败：状态 %d，响应 %+v", status, env)
	}
	timelineRun := decodeData[timelineResponse](t, env)
	if timelineRun.RunID != "run-1" || len(timelineRun.Events) < 19 || len(timelineRun.Events) > 20 {
		t.Fatalf("时间线投影长度错误：run=%q，事件数=%d", timelineRun.RunID, len(timelineRun.Events))
	}
	counts := make(map[string]int)
	seenIDs := make(map[string]struct{}, len(timelineRun.Events))
	for i, ev := range timelineRun.Events {
		if ev.RunID != "run-1" || ev.Version != int64(i+1) {
			t.Fatalf("时间线事件顺序或版本错误：%+v", ev)
		}
		if ev.ID == "" || len(ev.Payload) == 0 || ev.OccurredAt.IsZero() {
			t.Fatalf("时间线事件字段不完整：%+v", ev)
		}
		if _, exists := seenIDs[ev.ID]; exists {
			t.Fatalf("时间线事件标识重复：%s", ev.ID)
		}
		seenIDs[ev.ID] = struct{}{}
		counts[ev.Type]++
	}
	if timelineRun.Events[0].Type != domain.EventRunCreated {
		t.Fatalf("时间线首个事件类型错误：%s", timelineRun.Events[0].Type)
	}
	if counts[domain.EventRunCreated] != 1 || counts[domain.EventStepProposed] != 3 || counts[domain.EventStepApproved] != 3 || counts[domain.EventStepCompleted] != 3 || counts[domain.EventTelemetryImported] != 4 {
		t.Fatalf("时间线事件类型计数错误：%+v", counts)
	}
	if counts[domain.EventTelemetryCorrelated] < 5 || counts[domain.EventTelemetryCorrelated] > 6 {
		t.Fatalf("时间线关联事件计数错误：%+v", counts)
	}
	if counts[domain.EventStepRejected] != 0 || counts[domain.EventRunStopped] != 0 {
		t.Fatalf("时间线不应包含拒绝或终止事件：%+v", counts)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/projections/timeline", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取总体时间线投影失败：状态 %d，响应 %+v", status, env)
	}
	timelineAll := decodeData[timelineResponse](t, env)
	if timelineAll.RunID != "" || len(timelineAll.Events) != len(timelineRun.Events) {
		t.Fatalf("总体时间线投影长度错误：%d", len(timelineAll.Events))
	}

	runDetail := fetchRun(t, h, "run-1")
	if runDetail.Status != "active" || runDetail.StopReason != "" || runDetail.ApprovedSteps != 3 || runDetail.RejectedSteps != 0 || runDetail.CompletedSteps != 3 || runDetail.ProposedSteps != 3 || runDetail.DetectedSteps != 1 || runDetail.MissedSteps != 1 || runDetail.NoisySteps != 1 {
		t.Fatalf("运行摘要计数错误：%+v", runDetail)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/runs", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取运行列表失败：状态 %d，响应 %+v", status, env)
	}
	runList := decodeData[struct {
		Runs []runView `json:"runs"`
	}](t, env)
	if len(runList.Runs) != 1 || runList.Runs[0].RunID != "run-1" {
		t.Fatalf("运行列表数据错误：%+v", runList.Runs)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/run-1/steps/step-1/approve", nil)
	if status != http.StatusOK || !env.OK || env.Message != "步骤已完成，无需重复审批" {
		t.Fatalf("重复审批已完成步骤响应错误：状态 %d，响应 %+v", status, env)
	}
	approvedStep := decodeData[struct {
		Step stepView `json:"step"`
	}](t, env)
	if approvedStep.Step.StepID != "step-1" || approvedStep.Step.Status != domain.StepStatusCompleted {
		t.Fatalf("重复审批返回步骤错误：%+v", approvedStep.Step)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/run-missing/steps/step-1/approve", nil)
	if status != http.StatusNotFound || env.Code != "not_found" || !strings.Contains(env.Message, "运行不存在") {
		t.Fatalf("审批缺失运行响应错误：状态 %d，响应 %+v", status, env)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/run-1/steps/step-404/approve", nil)
	if status != http.StatusNotFound || env.Code != "not_found" || !strings.Contains(env.Message, "步骤不存在") {
		t.Fatalf("审批缺失步骤响应错误：状态 %d，响应 %+v", status, env)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/run-1/plan", nil)
	if status != http.StatusOK || !env.OK || env.Message != "已触发规划子代理" {
		t.Fatalf("手动触发规划响应错误：状态 %d，响应 %+v", status, env)
	}
	planResult := decodeData[struct {
		Accepted bool `json:"accepted"`
	}](t, env)
	if !planResult.Accepted {
		t.Fatalf("手动触发规划未被接受")
	}
	waitHTTP(t, 2*time.Second, "规划子代理收到手动触发调用", func() bool {
		return len(h.planner.callsSnapshot()) >= 2
	})

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/run-missing/plan", nil)
	if status != http.StatusNotFound || env.Code != "not_found" || !strings.Contains(env.Message, "运行不存在") {
		t.Fatalf("触发缺失运行规划响应错误：状态 %d，响应 %+v", status, env)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/kill-switch", map[string]any{"run_id": "run-1", "confirmed": false})
	if status != http.StatusBadRequest || env.Code != "invalid_argument" || env.Message != "Kill switch 操作需要确认" {
		t.Fatalf("未确认 Kill switch 响应错误：状态 %d，响应 %+v", status, env)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/kill-switch", map[string]any{"run_id": "run-1", "confirmed": true})
	if status != http.StatusOK || !env.OK || env.Message != "已通过 Kill switch 终止指定运行" {
		t.Fatalf("按运行触发 Kill switch 响应错误：状态 %d，响应 %+v", status, env)
	}
	killResult := decodeData[struct {
		Triggered   bool `json:"triggered"`
		StoppedRuns int  `json:"stopped_runs"`
	}](t, env)
	if !killResult.Triggered || killResult.StoppedRuns != 1 {
		t.Fatalf("按运行触发 Kill switch 结果错误：%+v", killResult)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/status", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取服务状态失败：状态 %d，响应 %+v", status, env)
	}
	statusAfterRunKill := decodeData[statusView](t, env)
	if statusAfterRunKill.KillSwitchActive || statusAfterRunKill.ActiveRuns != 0 || statusAfterRunKill.StatusZh != "运行中" {
		t.Fatalf("按运行触发 Kill switch 后服务状态错误：%+v", statusAfterRunKill)
	}

	stoppedRun := fetchRun(t, h, "run-1")
	if stoppedRun.Status != "stopped" || stoppedRun.StopReason != domain.ReasonKillSwitch || stoppedRun.StoppedAt != "2026-08-01T10:00:00Z" {
		t.Fatalf("已终止运行字段错误：%+v", stoppedRun)
	}
	stepsAfterStop := fetchSteps(t, h, "run-1")
	if stepsAfterStop.RunStatus != "stopped" || stepsAfterStop.StopReason != domain.ReasonKillSwitch {
		t.Fatalf("已终止运行的步骤列表状态错误：%+v", stepsAfterStop)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/run-1/plan", nil)
	if status != http.StatusConflict || env.Code != "failed_precondition" || !strings.Contains(env.Message, "运行已终止") {
		t.Fatalf("触发已终止运行规划响应错误：状态 %d，响应 %+v", status, env)
	}

	secondRun := createRunViaAPI(t, h, "eng-http-002")
	if secondRun.RunID != "run-2" || secondRun.Status != "active" {
		t.Fatalf("按运行终止后创建新运行失败：%+v", secondRun)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/kill-switch", map[string]any{"confirmed": true})
	if status != http.StatusOK || !env.OK || env.Message != "Kill switch 已触发，已终止 1 个运行" {
		t.Fatalf("全局 Kill switch 响应错误：状态 %d，响应 %+v", status, env)
	}
	globalKill := decodeData[struct {
		Triggered   bool `json:"triggered"`
		StoppedRuns int  `json:"stopped_runs"`
	}](t, env)
	if !globalKill.Triggered || globalKill.StoppedRuns != 1 {
		t.Fatalf("全局 Kill switch 结果错误：%+v", globalKill)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/status", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取服务状态失败：状态 %d，响应 %+v", status, env)
	}
	statusAfterGlobalKill := decodeData[statusView](t, env)
	if !statusAfterGlobalKill.KillSwitchActive || statusAfterGlobalKill.ActiveRuns != 0 || statusAfterGlobalKill.StatusZh != "Kill switch 已触发" {
		t.Fatalf("全局 Kill switch 后服务状态错误：%+v", statusAfterGlobalKill)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs", createRunPayload("eng-http-003"))
	if status != http.StatusConflict || env.Code != "failed_precondition" || !strings.Contains(env.Message, "Kill switch 已触发") {
		t.Fatalf("全局 Kill switch 后创建运行响应错误：状态 %d，响应 %+v", status, env)
	}

	secondStopped := fetchRun(t, h, "run-2")
	if secondStopped.Status != "stopped" || secondStopped.StopReason != domain.ReasonKillSwitch {
		t.Fatalf("全局 Kill switch 后第二个运行状态错误：%+v", secondStopped)
	}

	status, env = callAPI(t, h, http.MethodPost, "/api/v1/kill-switch", map[string]any{"confirmed": true})
	if status != http.StatusOK || !env.OK || env.Message != "Kill switch 已触发，已终止 0 个运行" {
		t.Fatalf("重复全局 Kill switch 响应错误：状态 %d，响应 %+v", status, env)
	}
	repeatKill := decodeData[struct {
		Triggered   bool `json:"triggered"`
		StoppedRuns int  `json:"stopped_runs"`
	}](t, env)
	if !repeatKill.Triggered || repeatKill.StoppedRuns != 0 {
		t.Fatalf("重复全局 Kill switch 结果错误：%+v", repeatKill)
	}

	status, env = callAPI(t, h, http.MethodGet, "/api/v1/runs", nil)
	if status != http.StatusOK || !env.OK {
		t.Fatalf("获取运行列表失败：状态 %d，响应 %+v", status, env)
	}
	finalRuns := decodeData[struct {
		Runs []runView `json:"runs"`
	}](t, env)
	if len(finalRuns.Runs) != 2 || finalRuns.Runs[0].RunID != "run-1" || finalRuns.Runs[1].RunID != "run-2" {
		t.Fatalf("最终运行列表错误：%+v", finalRuns.Runs)
	}
	for _, run := range finalRuns.Runs {
		if run.Status != "stopped" || run.StopReason != domain.ReasonKillSwitch {
			t.Fatalf("最终运行状态错误：%+v", run)
		}
	}
}

func readSSEEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	eventName := ""
	var dataLines []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("读取事件流失败：%v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if eventName == "" && len(dataLines) == 0 {
				continue
			}
			return eventName, strings.Join(dataLines, "\n")
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
}

func TestHTTPEventStream(t *testing.T) {
	h := newHTTPHarness(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.server.URL+"/api/v1/events?run_id=run-2", nil)
	if err != nil {
		t.Fatalf("构造事件流请求失败：%v", err)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		t.Fatalf("连接事件流失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("事件流状态码错误：%d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("事件流内容类型错误：%s", resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-cache" {
		t.Fatalf("事件流缓存头错误：%s", resp.Header.Get("Cache-Control"))
	}
	reader := bufio.NewReader(resp.Body)
	readyEvent, readyData := readSSEEvent(t, reader)
	if readyEvent != "ready" || !strings.Contains(readyData, "已连接到实时事件流") {
		t.Fatalf("事件流就绪消息错误：事件=%q，数据=%q", readyEvent, readyData)
	}

	time.Sleep(200 * time.Millisecond)

	firstRun := createRunViaAPI(t, h, "eng-sse-001")
	if firstRun.RunID != "run-1" {
		t.Fatalf("第一个运行标识错误：%s", firstRun.RunID)
	}
	secondRun := createRunViaAPI(t, h, "eng-sse-002")
	if secondRun.RunID != "run-2" {
		t.Fatalf("第二个运行标识错误：%s", secondRun.RunID)
	}

	eventName, data := readSSEEvent(t, reader)
	if eventName != "engine-event" {
		t.Fatalf("实时事件名称错误：%q，数据=%q", eventName, data)
	}
	var streamed struct {
		ID          string `json:"id"`
		StreamID    string `json:"stream_id"`
		Version     int64  `json:"version"`
		Type        string `json:"type"`
		PayloadJSON string `json:"payload_json"`
		RecordedAt  string `json:"recorded_at"`
	}
	if err := json.Unmarshal([]byte(data), &streamed); err != nil {
		t.Fatalf("实时事件数据不是合法 JSON：%v，原文：%s", err, data)
	}
	if streamed.StreamID != "run:run-2" || streamed.Type != domain.EventRunCreated || streamed.Version != 1 || streamed.ID == "" || streamed.RecordedAt == "" {
		t.Fatalf("实时事件过滤或字段错误：%+v", streamed)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(streamed.PayloadJSON), &payload); err != nil {
		t.Fatalf("实时事件载荷不是合法 JSON：%v", err)
	}
	if payload["run_id"] != "run-2" || payload["engagement_id"] != "eng-sse-002" {
		t.Fatalf("实时事件载荷内容错误：%+v", payload)
	}
	cancel()
}

// TestHTTPRestartRun 验证重新运行端点：按原授权范围创建新运行、窗口覆盖、进行中拒绝。
func TestHTTPRestartRun(t *testing.T) {
	h := newHTTPHarness(t, nil)
	run := createRunViaAPI(t, h, "eng-restart-001")
	runID := run.RunID
	if runID == "" {
		t.Fatal("创建运行失败")
	}
	// 进行中的运行拒绝重新运行
	status, env := callAPI(t, h, http.MethodPost, "/api/v1/runs/"+runID+"/restart", map[string]any{})
	if status != http.StatusConflict {
		t.Fatalf("预期进行中运行返回 409，实际 %d：%+v", status, env)
	}
	if env.Code != "run_not_stopped" {
		t.Fatalf("预期错误码 run_not_stopped，实际 %s", env.Code)
	}
	// 终止后重新运行：沿用原时间窗
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/kill-switch", map[string]any{"run_id": runID, "confirmed": true})
	if status != http.StatusOK {
		t.Fatalf("触发终止失败：%d", status)
	}
	waitHTTP(t, 5*time.Second, "运行已停止", func() bool {
		status, env = callAPI(t, h, http.MethodGet, "/api/v1/runs/"+runID, nil)
		if status != http.StatusOK {
			return false
		}
		view := decodeData[struct {
			Run runView `json:"run"`
		}](t, env)
		return view.Run.Status == "stopped"
	})
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/"+runID+"/restart", map[string]any{})
	if status != http.StatusOK || !env.OK {
		t.Fatalf("重新运行失败：%d %+v", status, env)
	}
	data := decodeData[struct {
		Run         runView `json:"run"`
		SourceRunID string  `json:"source_run_id"`
	}](t, env)
	if data.SourceRunID != runID {
		t.Fatalf("预期 source_run_id=%s，实际 %s", runID, data.SourceRunID)
	}
	if data.Run.RunID == "" || data.Run.RunID == runID {
		t.Fatalf("预期生成新运行 ID，实际 %+v", data.Run)
	}
	if data.Run.EngagementID != "eng-restart-001" || data.Run.MaxSteps != 10 {
		t.Fatalf("新运行未沿用原授权参数：%+v", data.Run)
	}
	if data.Run.Allowlist == nil || len(data.Run.Allowlist) != 3 {
		t.Fatalf("新运行允许列表未沿用：%+v", data.Run.Allowlist)
	}
	// 覆盖时间窗
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/"+runID+"/restart", map[string]any{
		"window_start": "2026-09-01T09:00:00Z",
		"window_end":   "2026-09-01T12:00:00Z",
	})
	if status != http.StatusOK {
		t.Fatalf("覆盖时间窗重新运行失败：%d", status)
	}
	data2 := decodeData[struct {
		Run runView `json:"run"`
	}](t, env)
	if data2.Run.WindowStart != "2026-09-01T09:00:00Z" {
		t.Fatalf("时间窗覆盖失败：%+v", data2.Run)
	}
	// 不存在的运行返回 404
	status, env = callAPI(t, h, http.MethodPost, "/api/v1/runs/missing/restart", map[string]any{})
	if status != http.StatusNotFound {
		t.Fatalf("预期缺失运行返回 404，实际 %d：%+v", status, env)
	}
}
