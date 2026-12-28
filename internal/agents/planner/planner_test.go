package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"

	"nezha_cyber_offsec/internal/llm"
)

type fakeProvider struct {
	mu       sync.Mutex
	requests []llm.Request
	contexts []context.Context
	respond  func(ctx context.Context, req llm.Request) (llm.Response, error)
}

func (f *fakeProvider) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.contexts = append(f.contexts, ctx)
	f.mu.Unlock()
	if f.respond == nil {
		return llm.Response{}, errors.New("未配置模拟响应")
	}
	return f.respond(ctx, req)
}

func (f *fakeProvider) lastRequest(t *testing.T) llm.Request {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		t.Fatal("模型提供方未收到请求")
	}
	return f.requests[len(f.requests)-1]
}

func staticProvider(content string) *fakeProvider {
	return &fakeProvider{respond: func(ctx context.Context, req llm.Request) (llm.Response, error) {
		return llm.Response{Content: content, Model: "deepseek-chat"}, nil
	}}
}

type proposalMap map[string]any

func makeProposal(action, target, rationale string, signals ...string) proposalMap {
	if signals == nil {
		signals = []string{"预期基线信号"}
	}
	return proposalMap{
		"action":           action,
		"target":           target,
		"rationale":        rationale,
		"expected_signals": signals,
	}
}

func planContent(t *testing.T, proposals ...proposalMap) string {
	t.Helper()
	items := make([]any, 0, len(proposals))
	for _, proposal := range proposals {
		items = append(items, map[string]any(proposal))
	}
	raw, err := json.Marshal(map[string]any{"proposals": items})
	if err != nil {
		t.Fatalf("构造规划输出失败：%v", err)
	}
	return string(raw)
}

func baseInput() PlanInput {
	return PlanInput{
		RunID:          "run-001",
		EngagementID:   "eng-001",
		Allowlist:      []string{"example.com", "*.example.org", "10.0.0.0/8"},
		WindowStart:    "2026-06-01T08:00:00Z",
		WindowEnd:      "2026-06-01T12:00:00Z",
		MaxSteps:       30,
		ApprovedSteps:  1,
		RemainingSteps: 29,
	}
}

func TestDraftInitialPlanTable(t *testing.T) {
	cases := []struct {
		name      string
		proposals []proposalMap
	}{
		{
			name:      "单条提案",
			proposals: []proposalMap{makeProposal("http_baseline", "example.com", "核验 HTTP 基线响应", "状态码", "响应头")},
		},
		{
			name: "两条提案",
			proposals: []proposalMap{
				makeProposal("http_baseline", "example.com", "核验 HTTP 基线响应", "状态码"),
				makeProposal("dns_baseline", "example.com", "核验 DNS 基线解析", "A 记录"),
			},
		},
		{
			name: "三条提案",
			proposals: []proposalMap{
				makeProposal("http_baseline", "example.com", "核验 HTTP 基线响应", "状态码"),
				makeProposal("dns_baseline", "api.example.org", "核验 DNS 基线解析", "A 记录"),
				makeProposal("tls_baseline", "10.0.0.5", "核验 TLS 基线握手", "证书链"),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := staticProvider(planContent(t, tc.proposals...))
			p := New(provider)
			suggestions, err := p.Draft(context.Background(), baseInput())
			if err != nil {
				t.Fatalf("规划失败：%v", err)
			}
			if len(suggestions) != len(tc.proposals) {
				t.Fatalf("提案数量期望 %d，实际 %d", len(tc.proposals), len(suggestions))
			}
			for index, proposal := range tc.proposals {
				got := suggestions[index]
				wantSignals := make([]string, 0)
				for _, raw := range proposal["expected_signals"].([]string) {
					wantSignals = append(wantSignals, raw)
				}
				if got.Action != proposal["action"] || got.Target != proposal["target"] || got.Rationale != proposal["rationale"] || got.RevisesStepID != "" {
					t.Fatalf("第 %d 条提案字段错误：%+v", index, got)
				}
				if !reflect.DeepEqual(got.ExpectedSignals, wantSignals) {
					t.Fatalf("第 %d 条预期信号错误：%v", index, got.ExpectedSignals)
				}
			}
			req := provider.lastRequest(t)
			for _, keyword := range []string{"JSON", "retest", "禁止脚本、命令、原始请求体、请求头、攻击载荷"} {
				if !strings.Contains(req.System, keyword) {
					t.Fatalf("系统提示应包含关键词 %q：%s", keyword, req.System)
				}
			}
			for _, keyword := range []string{"可用动作目录", "http_baseline", "dns_baseline", "tls_baseline"} {
				if !strings.Contains(req.User, keyword) {
					t.Fatalf("用户消息应包含动作目录关键词 %q：%s", keyword, req.User)
				}
			}
			if req.MaxTokens != 900 {
				t.Fatalf("MaxTokens 期望 900，实际 %d", req.MaxTokens)
			}
			jsonPart := strings.SplitN(req.User, "规划输入摘要：\n", 2)
			if len(jsonPart) != 2 {
				t.Fatalf("用户消息缺少规划输入摘要分隔：%s", req.User)
			}
			var payload map[string]any
			if err := json.Unmarshal([]byte(jsonPart[1]), &payload); err != nil {
				t.Fatalf("用户消息摘要应为合法 JSON：%v", err)
			}
			if payload["run_id"] != "run-001" || payload["engagement_id"] != "eng-001" {
				t.Fatalf("用户消息缺少运行或授权标识：%v", payload)
			}
			if payload["window_start"] != "2026-06-01T08:00:00Z" || payload["window_end"] != "2026-06-01T12:00:00Z" {
				t.Fatalf("用户消息时间窗错误：%v", payload)
			}
			if payload["max_steps"] != float64(30) || payload["approved_steps"] != float64(1) || payload["remaining_steps"] != float64(29) {
				t.Fatalf("用户消息额度字段错误：%v", payload)
			}
			recent, ok := payload["recent"].([]any)
			if !ok || len(recent) != 0 {
				t.Fatalf("未提供近期步骤时 recent 应为空数组：%#v", payload["recent"])
			}
			if _, exists := payload["retest"]; exists {
				t.Fatalf("首次规划不应包含 retest 字段：%v", payload["retest"])
			}
			allowlist, ok := payload["allowlist"].([]any)
			if !ok || len(allowlist) != 3 || allowlist[0] != "example.com" {
				t.Fatalf("用户消息允许列表错误：%v", payload["allowlist"])
			}
		})
	}
}

func TestDraftUserPayloadIncludesRecentAndRetest(t *testing.T) {
	provider := staticProvider(planContent(t, makeProposal("tls_baseline", "example.com", "改用 TLS 基线复核", "握手结果")))
	p := New(provider)
	input := baseInput()
	input.Recent = []RecentStep{
		{StepID: "step-1", Action: "http_baseline", Target: "example.com", Outcome: "rejected", ReasonCode: "rate_limited", ReasonZh: "每分钟批准次数已达上限"},
		{StepID: "step-2", Action: "dns_baseline", Target: "example.com", Outcome: "completed", ReceiptStatus: "error"},
	}
	input.Retest = &RetestHint{StepID: "step-2", Action: "dns_baseline", Target: "example.com", ReceiptStatus: "error"}
	suggestions, err := p.Draft(context.Background(), input)
	if err != nil {
		t.Fatalf("修订规划失败：%v", err)
	}
	if len(suggestions) != 1 || suggestions[0].RevisesStepID != "step-2" || suggestions[0].Action != "tls_baseline" {
		t.Fatalf("修订建议错误：%+v", suggestions)
	}
	req := provider.lastRequest(t)
	jsonPart := strings.SplitN(req.User, "规划输入摘要：\n", 2)
	if len(jsonPart) != 2 {
		t.Fatalf("用户消息缺少规划输入摘要分隔：%s", req.User)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(jsonPart[1]), &payload); err != nil {
		t.Fatalf("用户消息摘要应为合法 JSON：%v", err)
	}
	recent, ok := payload["recent"].([]any)
	if !ok || len(recent) != 2 {
		t.Fatalf("recent 应包含两条记录：%#v", payload["recent"])
	}
	first, _ := recent[0].(map[string]any)
	if first["step_id"] != "step-1" || first["outcome"] != "rejected" || first["reason_code"] != "rate_limited" || first["reason_zh"] != "每分钟批准次数已达上限" {
		t.Fatalf("第一条近期步骤字段错误：%v", first)
	}
	if _, exists := first["receipt_status"]; exists {
		t.Fatalf("空回执状态应省略：%v", first)
	}
	second, _ := recent[1].(map[string]any)
	if second["step_id"] != "step-2" || second["receipt_status"] != "error" {
		t.Fatalf("第二条近期步骤字段错误：%v", second)
	}
	if _, exists := second["reason_code"]; exists {
		t.Fatalf("空原因码应省略：%v", second)
	}
	retest, ok := payload["retest"].(map[string]any)
	if !ok {
		t.Fatalf("retest 字段缺失：%#v", payload["retest"])
	}
	if retest["step_id"] != "step-2" || retest["action"] != "dns_baseline" || retest["receipt_status"] != "error" {
		t.Fatalf("retest 字段错误：%v", retest)
	}
	if _, exists := retest["reason_code"]; exists {
		t.Fatalf("retest 空原因码应省略：%v", retest)
	}
}

func TestDraftInvalidOutputsTable(t *testing.T) {
	valid := planContent(t, makeProposal("http_baseline", "example.com", "核验 HTTP 基线响应", "状态码"))
	longTarget := strings.Repeat("a", 254)
	longRationale := strings.Repeat("理", 501)
	sixSignals := []string{"1", "2", "3", "4", "5", "6"}
	signalWithEmpty := []string{"ok", ""}
	signalTooLong := []string{strings.Repeat("信", 201)}
	cases := []struct {
		name        string
		content     string
		errContains string
	}{
		{name: "空输出", content: "   ", errContains: "规划器输出无效：LLM 输出为空"},
		{name: "纯文本", content: "这是规划结果", errContains: "规划器输出无效：JSON 校验失败：格式错误"},
		{name: "Markdown代码围栏", content: "```json\n" + valid + "\n```", errContains: "规划器输出无效：JSON 校验失败"},
		{name: "顶层数组", content: `[{"action":"http_baseline"}]`, errContains: "$：类型错误，应为 object"},
		{name: "缺少提案字段", content: `{}`, errContains: "$：缺少必填字段 proposals"},
		{name: "未知顶层字段", content: strings.TrimSuffix(valid, "}") + `,"script":"id"}`, errContains: "$.script：未知字段"},
		{name: "重复顶层字段", content: `{"proposals":` + jsonArrayOf(t, makeProposal("http_baseline", "example.com", "理由")) + `,"proposals":` + jsonArrayOf(t, makeProposal("dns_baseline", "example.com", "理由")) + `}`, errContains: "JSON 校验失败：字段 proposals 重复"},
		{name: "尾随合法内容", content: valid + ` {"proposals":[]}`, errContains: "末尾存在多余内容"},
		{name: "尾随非法内容", content: valid + ` 结束`, errContains: "末尾存在非法尾随内容"},
		{name: "空提案数组", content: `{"proposals":[]}`, errContains: "$.proposals：数量不足，至少需要 1 项"},
		{name: "提案数量超过上限", content: planContent(t,
			makeProposal("http_baseline", "example.com", "理由一"),
			makeProposal("dns_baseline", "example.com", "理由二"),
			makeProposal("tls_baseline", "example.com", "理由三"),
			makeProposal("http_baseline", "example.com", "理由四"),
		), errContains: "$.proposals：数量超出限制，最多允许 3 项"},
		{name: "提案为空值", content: `{"proposals":[null]}`, errContains: "$.proposals[0]：类型错误，应为 object"},
		{name: "提案缺少动作", content: `{"proposals":[{"target":"example.com","rationale":"理由","expected_signals":["信号"]}]}`, errContains: "$.proposals[0]：缺少必填字段 action"},
		{name: "非法动作枚举", content: planContent(t, makeProposal("shell_exec", "example.com", "理由")), errContains: "$.proposals[0].action：枚举值无效"},
		{name: "提案附带脚本字段", content: planContent(t, proposalMap{"action": "http_baseline", "target": "example.com", "rationale": "理由", "expected_signals": []string{"信号"}, "script": "curl example.com"}), errContains: "$.proposals[0].script：未知字段"},
		{name: "提案附带载荷字段", content: planContent(t, proposalMap{"action": "http_baseline", "target": "example.com", "rationale": "理由", "expected_signals": []string{"信号"}, "payload": "x"}), errContains: "$.proposals[0].payload：未知字段"},
		{name: "提案附带请求头字段", content: planContent(t, proposalMap{"action": "http_baseline", "target": "example.com", "rationale": "理由", "expected_signals": []string{"信号"}, "headers": map[string]string{"X": "Y"}}), errContains: "$.proposals[0].headers：未知字段"},
		{name: "提案附带请求体字段", content: planContent(t, proposalMap{"action": "http_baseline", "target": "example.com", "rationale": "理由", "expected_signals": []string{"信号"}, "body": "x"}), errContains: "$.proposals[0].body：未知字段"},
		{name: "第二条提案未知字段", content: planContent(t,
			makeProposal("http_baseline", "example.com", "理由一"),
			proposalMap{"action": "dns_baseline", "target": "example.com", "rationale": "理由二", "expected_signals": []string{"信号"}, "script": "dig"},
		), errContains: "$.proposals[1].script：未知字段"},
		{name: "缺少理由", content: `{"proposals":[{"action":"http_baseline","target":"example.com","expected_signals":["信号"]}]}`, errContains: "$.proposals[0]：缺少必填字段 rationale"},
		{name: "空目标", content: planContent(t, makeProposal("http_baseline", "", "理由")), errContains: "$.proposals[0].target：长度不足，至少 1 个字符"},
		{name: "目标类型错误", content: `{"proposals":[{"action":"http_baseline","target":123,"rationale":"理由","expected_signals":["信号"]}]}`, errContains: "$.proposals[0].target：类型错误，应为 string"},
		{name: "目标超长", content: planContent(t, makeProposal("http_baseline", longTarget, "理由")), errContains: "$.proposals[0].target：长度超出限制，最多 253 个字符"},
		{name: "理由为空", content: planContent(t, makeProposal("http_baseline", "example.com", "")), errContains: "$.proposals[0].rationale：长度不足，至少 1 个字符"},
		{name: "理由超长", content: planContent(t, makeProposal("http_baseline", "example.com", longRationale)), errContains: "$.proposals[0].rationale：长度超出限制，最多 500 个字符"},
		{name: "预期信号为空", content: planContent(t, proposalMap{"action": "http_baseline", "target": "example.com", "rationale": "理由", "expected_signals": []string{}}), errContains: "$.proposals[0].expected_signals：数量不足，至少需要 1 项"},
		{name: "预期信号超数量", content: planContent(t, makeProposal("http_baseline", "example.com", "理由", sixSignals...)), errContains: "$.proposals[0].expected_signals：数量超出限制，最多允许 5 项"},
		{name: "预期信号含空字符串", content: planContent(t, makeProposal("http_baseline", "example.com", "理由", signalWithEmpty...)), errContains: "$.proposals[0].expected_signals[1]：长度不足，至少 1 个字符"},
		{name: "预期信号元素超长", content: planContent(t, makeProposal("http_baseline", "example.com", "理由", signalTooLong...)), errContains: "$.proposals[0].expected_signals[0]：长度超出限制，最多 200 个字符"},
		{name: "预期信号非数组", content: `{"proposals":[{"action":"http_baseline","target":"example.com","rationale":"理由","expected_signals":"信号"}]}`, errContains: "$.proposals[0].expected_signals：类型错误，应为 array"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := staticProvider(tc.content)
			suggestions, err := New(provider).Draft(context.Background(), baseInput())
			if err == nil {
				t.Fatalf("期望错误包含 %q，实际成功返回 %+v", tc.errContains, suggestions)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
			}
			if suggestions != nil {
				t.Fatalf("失败时不应返回建议：%+v", suggestions)
			}
		})
	}
}

func jsonArrayOf(t *testing.T, proposals ...proposalMap) string {
	t.Helper()
	items := make([]any, 0, len(proposals))
	for _, proposal := range proposals {
		items = append(items, map[string]any(proposal))
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("构造提案数组失败：%v", err)
	}
	return string(raw)
}

func TestDraftBoundaryValuesAccepted(t *testing.T) {
	target := strings.Repeat("a", 253)
	rationale := strings.Repeat("理", 500)
	signals := []string{
		strings.Repeat("甲", 200),
		strings.Repeat("乙", 200),
		strings.Repeat("丙", 200),
		strings.Repeat("丁", 200),
		strings.Repeat("戊", 200),
	}
	provider := staticProvider(planContent(t, makeProposal("tls_baseline", target, rationale, signals...)))
	suggestions, err := New(provider).Draft(context.Background(), baseInput())
	if err != nil {
		t.Fatalf("边界长度应通过校验：%v", err)
	}
	if len(suggestions) != 1 || len(suggestions[0].Target) != 253 || len([]rune(suggestions[0].Rationale)) != 500 || len(suggestions[0].ExpectedSignals) != 5 {
		t.Fatalf("边界提案解析错误：%+v", suggestions)
	}
	for _, signal := range suggestions[0].ExpectedSignals {
		if len([]rune(signal)) != 200 {
			t.Fatalf("边界信号长度错误：%d", len([]rune(signal)))
		}
	}
}

func TestDraftRetestRulesTable(t *testing.T) {
	retest := &RetestHint{StepID: "step-failed", Action: "http_baseline", Target: "example.com", ReceiptStatus: "error"}
	cases := []struct {
		name        string
		retest      *RetestHint
		proposals   []proposalMap
		wantAction  string
		errContains string
	}{
		{name: "改用DNS基线修订通过", retest: retest, proposals: []proposalMap{makeProposal("dns_baseline", "example.com", "HTTP 回执异常，改用 DNS 基线复核", "解析结果")}, wantAction: "dns_baseline"},
		{name: "改用TLS基线修订通过", retest: &RetestHint{StepID: "step-dns", Action: "dns_baseline", Target: "example.com", ReasonCode: "rate_limited", ReasonZh: "限速"}, proposals: []proposalMap{makeProposal("tls_baseline", "example.com", "改用 TLS 基线复核", "握手结果")}, wantAction: "tls_baseline"},
		{name: "修订返回两条提案被拒绝", retest: retest, proposals: []proposalMap{makeProposal("dns_baseline", "example.com", "修订一"), makeProposal("tls_baseline", "example.com", "修订二")}, errContains: "修订规划必须且只能包含 1 条提案"},
		{name: "修订使用相同动作类型被拒绝", retest: retest, proposals: []proposalMap{makeProposal("http_baseline", "example.com", "重复 HTTP 基线")}, errContains: "修订提案必须使用与失败步骤不同的动作类型"},
		{name: "修订空提案数组被结构校验拒绝", retest: retest, proposals: []proposalMap{}, errContains: "$.proposals：数量不足，至少需要 1 项"},
		{name: "修订返回超过上限仍先报数量限制", retest: retest, proposals: []proposalMap{makeProposal("dns_baseline", "example.com", "一"), makeProposal("tls_baseline", "example.com", "二"), makeProposal("dns_baseline", "example.com", "三"), makeProposal("tls_baseline", "example.com", "四")}, errContains: "$.proposals：数量超出限制，最多允许 3 项"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			provider := staticProvider(planContent(t, tc.proposals...))
			input := baseInput()
			input.Retest = tc.retest
			suggestions, err := New(provider).Draft(context.Background(), input)
			if tc.errContains != "" {
				if err == nil || !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("期望错误包含 %q，实际 suggestions=%+v err=%v", tc.errContains, suggestions, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("修订规划应成功：%v", err)
			}
			if len(suggestions) != 1 {
				t.Fatalf("修订规划应返回 1 条建议：%d", len(suggestions))
			}
			got := suggestions[0]
			if got.Action != tc.wantAction || got.RevisesStepID != tc.retest.StepID {
				t.Fatalf("修订建议错误：%+v", got)
			}
			if got.Rationale != tc.proposals[0]["rationale"] || got.Target != tc.proposals[0]["target"] {
				t.Fatalf("修订建议内容错误：%+v", got)
			}
		})
	}
}

func TestDraftProviderErrorIsWrapped(t *testing.T) {
	sentinel := errors.New("上游网关不可用")
	provider := &fakeProvider{respond: func(ctx context.Context, req llm.Request) (llm.Response, error) {
		return llm.Response{}, sentinel
	}}
	_, err := New(provider).Draft(context.Background(), baseInput())
	if err == nil {
		t.Fatal("模型提供方错误应返回")
	}
	if !errors.Is(err, sentinel) {
		t.Fatalf("错误应包装原始错误：%v", err)
	}
	if !strings.Contains(err.Error(), "规划器调用模型失败：上游网关不可用") {
		t.Fatalf("错误信息应带中文前缀：%v", err)
	}
}

func TestDraftAdaptiveEvidencePayload(t *testing.T) {
	provider := staticProvider(planContent(t, makeProposal("tls_baseline", "example.com", "针对检测缺口改用 TLS 补充验证", "握手结果")))
	p := New(provider)
	input := baseInput()
	input.Recent = []RecentStep{{
		StepID:                    "step-1",
		Action:                    "http_baseline",
		Target:                    "example.com",
		Outcome:                   "completed",
		ReceiptStatus:             "failed",
		ReceiptError:              "连接被拒绝",
		Tool:                      "curl",
		CorrelationClassification: "noisy",
		AlertCount:                3,
	}}
	input.Retest = &RetestHint{
		StepID:                    "step-1",
		Action:                    "http_baseline",
		Target:                    "example.com",
		ReceiptStatus:             "failed",
		ReceiptError:              "连接被拒绝",
		Tool:                      "curl",
		CorrelationClassification: "noisy",
		AlertCount:                3,
	}
	input.Attempted = []AttemptedStep{{
		Action:                    "http_baseline",
		Target:                    "example.com",
		Outcome:                   "completed",
		ReceiptStatus:             "failed",
		CorrelationClassification: "noisy",
	}}
	input.Gaps = []GapHint{{
		StepID:         "step-1",
		Action:         "http_baseline",
		Target:         "example.com",
		Classification: "noisy",
		AlertCount:     3,
	}}
	if _, err := p.Draft(context.Background(), input); err != nil {
		t.Fatalf("规划失败：%v", err)
	}
	req := provider.lastRequest(t)
	for _, keyword := range []string{"recent", "attempted", "gaps", "correlation_classification", "receipt_error"} {
		if !strings.Contains(req.System, keyword) {
			t.Fatalf("系统提示应包含自适应证据关键词 %q：%s", keyword, req.System)
		}
	}
	jsonPart := strings.SplitN(req.User, "规划输入摘要：\n", 2)
	if len(jsonPart) != 2 {
		t.Fatalf("用户消息缺少规划输入摘要分隔：%s", req.User)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(jsonPart[1]), &payload); err != nil {
		t.Fatalf("用户消息摘要应为合法 JSON：%v", err)
	}
	recent := payload["recent"].([]any)[0].(map[string]any)
	if recent["receipt_error"] != "连接被拒绝" || recent["tool"] != "curl" || recent["correlation_classification"] != "noisy" || recent["alert_count"] != float64(3) {
		t.Fatalf("近期步骤证据字段错误：%v", recent)
	}
	retest := payload["retest"].(map[string]any)
	if retest["receipt_error"] != "连接被拒绝" || retest["tool"] != "curl" || retest["correlation_classification"] != "noisy" || retest["alert_count"] != float64(3) {
		t.Fatalf("复测提示证据字段错误：%v", retest)
	}
	attempted := payload["attempted"].([]any)
	if len(attempted) != 1 {
		t.Fatalf("attempted 应包含 1 条记录：%#v", attempted)
	}
	attemptedItem := attempted[0].(map[string]any)
	if attemptedItem["action"] != "http_baseline" || attemptedItem["target"] != "example.com" || attemptedItem["correlation_classification"] != "noisy" || attemptedItem["receipt_status"] != "failed" {
		t.Fatalf("attempted 字段错误：%v", attemptedItem)
	}
	gaps := payload["gaps"].([]any)
	if len(gaps) != 1 {
		t.Fatalf("gaps 应包含 1 条记录：%#v", gaps)
	}
	gap := gaps[0].(map[string]any)
	if gap["step_id"] != "step-1" || gap["action"] != "http_baseline" || gap["classification"] != "noisy" || gap["alert_count"] != float64(3) {
		t.Fatalf("gaps 字段错误：%v", gap)
	}
}

func TestDraftEmptyAvailableActionsRejected(t *testing.T) {
	provider := staticProvider(planContent(t, makeProposal("http_baseline", "example.com", "核验")))
	input := baseInput()
	input.AvailableActions = []string{}
	_, err := New(provider).Draft(context.Background(), input)
	if err == nil || !strings.Contains(err.Error(), "当前没有可用动作") {
		t.Fatalf("空动作目录应返回中文错误：%v", err)
	}
	if len(provider.requests) != 0 {
		t.Fatalf("空动作目录不应调用模型：%d", len(provider.requests))
	}
}

func TestDraftAvailableActionsRestrictSchema(t *testing.T) {
	provider := staticProvider(planContent(t, makeProposal("http_baseline", "example.com", "核验")))
	input := baseInput()
	input.AvailableActions = []string{"dns_baseline"}
	_, err := New(provider).Draft(context.Background(), input)
	if err == nil || !strings.Contains(err.Error(), "规划器输出无效") || !strings.Contains(err.Error(), "枚举值无效") {
		t.Fatalf("动作目录外的枚举应被严格 Schema 拒绝：%v", err)
	}
}

func TestDraftConcurrentAvailableActionsSchemas(t *testing.T) {
	provider := &fakeProvider{respond: func(ctx context.Context, req llm.Request) (llm.Response, error) {
		action := "http_baseline"
		if strings.Contains(req.User, "- dns_baseline：") {
			action = "dns_baseline"
		}
		return llm.Response{Content: planContent(t, makeProposal(action, "example.com", "并发规划核验"))}, nil
	}}
	p := New(provider)
	var wg sync.WaitGroup
	errCh := make(chan error, 64)
	for i := 0; i < 16; i++ {
		action := "http_baseline"
		if i%2 == 1 {
			action = "dns_baseline"
		}
		wg.Add(1)
		go func(action string) {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				input := baseInput()
				input.AvailableActions = []string{action}
				suggestions, err := p.Draft(context.Background(), input)
				if err != nil {
					errCh <- fmt.Errorf("并发规划失败（%s）：%w", action, err)
					return
				}
				if len(suggestions) != 1 || suggestions[0].Action != action {
					errCh <- fmt.Errorf("并发规划动作错误（%s）：%+v", action, suggestions)
					return
				}
			}
		}(action)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
}

func TestDraftNilPlannerAndProvider(t *testing.T) {
	cases := []struct {
		name    string
		planner *Planner
	}{
		{name: "New传入nil", planner: New(nil)},
		{name: "nil接收者", planner: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			suggestions, err := tc.planner.Draft(context.Background(), baseInput())
			if err == nil || !strings.Contains(err.Error(), "规划器未配置模型提供方") {
				t.Fatalf("期望缺少提供方错误，实际 suggestions=%+v err=%v", suggestions, err)
			}
			if suggestions != nil {
				t.Fatalf("失败时不应返回建议：%+v", suggestions)
			}
		})
	}
}

func TestDraftPassesContextToProvider(t *testing.T) {
	type ctxKey string
	key := ctxKey("请求追踪")
	provider := &fakeProvider{respond: func(ctx context.Context, req llm.Request) (llm.Response, error) {
		if ctx.Value(key) != "trace-001" {
			t.Errorf("上下文值未透传：%v", ctx.Value(key))
		}
		return llm.Response{Content: planContent(t, makeProposal("http_baseline", "example.com", "核验 HTTP 基线响应"))}, nil
	}}
	ctx := context.WithValue(context.Background(), key, "trace-001")
	if _, err := New(provider).Draft(ctx, baseInput()); err != nil {
		t.Fatalf("规划失败：%v", err)
	}
	if len(provider.contexts) != 1 || provider.contexts[0] != ctx {
		t.Fatal("规划器应将原始上下文透传给模型提供方")
	}

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	cancelProvider := &fakeProvider{respond: func(ctx context.Context, req llm.Request) (llm.Response, error) {
		if err := ctx.Err(); err != nil {
			return llm.Response{}, err
		}
		return llm.Response{Content: planContent(t, makeProposal("http_baseline", "example.com", "核验"))}, nil
	}}
	_, err := New(cancelProvider).Draft(canceled, baseInput())
	if err == nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("已取消上下文应返回取消错误：%v", err)
	}
	if !strings.Contains(err.Error(), "规划器调用模型失败") {
		t.Fatalf("错误应带中文前缀：%v", err)
	}
}
