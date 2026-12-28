package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/bus"
	"nezha_cyber_offsec/internal/domain"
)

func TestCreateRunValidationTable(t *testing.T) {
	tooMany := make([]string, 0, 51)
	for i := 0; i < 51; i++ {
		tooMany = append(tooMany, strings.Repeat("a", i+1)+".example")
	}
	cases := []struct {
		name        string
		mutate      func(input *CreateRunInput)
		errContains string
	}{
		{name: "空授权编号", mutate: func(input *CreateRunInput) { input.EngagementID = "" }, errContains: "授权编号格式无效"},
		{name: "授权编号以符号开头", mutate: func(input *CreateRunInput) { input.EngagementID = "-eng" }, errContains: "授权编号格式无效"},
		{name: "授权编号含空格", mutate: func(input *CreateRunInput) { input.EngagementID = "eng 001" }, errContains: "授权编号格式无效"},
		{name: "授权编号含中文", mutate: func(input *CreateRunInput) { input.EngagementID = "授权-001" }, errContains: "授权编号格式无效"},
		{name: "授权编号超长", mutate: func(input *CreateRunInput) { input.EngagementID = strings.Repeat("e", 65) }, errContains: "授权编号格式无效"},
		{name: "空允许列表", mutate: func(input *CreateRunInput) { input.Allowlist = nil }, errContains: "允许列表不能为空"},
		{name: "允许列表条目超过上限", mutate: func(input *CreateRunInput) { input.Allowlist = tooMany }, errContains: "允许列表条目不能超过 50 个"},
		{name: "允许列表裸IP", mutate: func(input *CreateRunInput) { input.Allowlist = []string{"1.2.3.4"} }, errContains: "允许列表条目无效"},
		{name: "允许列表非法域名", mutate: func(input *CreateRunInput) { input.Allowlist = []string{"bad_host.example.com"} }, errContains: "允许列表条目无效"},
		{name: "允许列表空字符串", mutate: func(input *CreateRunInput) { input.Allowlist = []string{"example.com", "   "} }, errContains: "允许列表条目无效"},
		{name: "时间窗起点为空", mutate: func(input *CreateRunInput) { input.WindowStart = time.Time{} }, errContains: "授权时间窗起止时间不能为空"},
		{name: "时间窗终点为空", mutate: func(input *CreateRunInput) { input.WindowEnd = time.Time{} }, errContains: "授权时间窗起止时间不能为空"},
		{name: "时间窗终点等于起点", mutate: func(input *CreateRunInput) { input.WindowEnd = input.WindowStart }, errContains: "授权时间窗结束时间必须晚于开始时间"},
		{name: "时间窗终点早于起点", mutate: func(input *CreateRunInput) { input.WindowEnd = input.WindowStart.Add(-time.Second) }, errContains: "授权时间窗结束时间必须晚于开始时间"},
		{name: "最大步骤额度为负", mutate: func(input *CreateRunInput) { input.MaxSteps = -1 }, errContains: "最大批准步骤额度必须在 1 到 1000 之间"},
		{name: "最大步骤额度超限", mutate: func(input *CreateRunInput) { input.MaxSteps = 1001 }, errContains: "最大批准步骤额度必须在 1 到 1000 之间"},
		{name: "每分钟额度为负", mutate: func(input *CreateRunInput) { input.MaxStepsPerMinute = -1 }, errContains: "每分钟最大批准步骤数必须在 1 到 1000 之间"},
		{name: "每分钟额度超限", mutate: func(input *CreateRunInput) { input.MaxStepsPerMinute = 1001 }, errContains: "每分钟最大批准步骤数必须在 1 到 1000 之间"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, harnessOptions{})
			input := validCreateInput()
			input.Allowlist = append([]string(nil), input.Allowlist...)
			tc.mutate(&input)
			run, err := h.svc.CreateRun(context.Background(), input)
			if err == nil {
				t.Fatalf("期望校验错误，实际创建成功：%+v", run)
			}
			if !IsValidationError(err) {
				t.Fatalf("应返回校验错误类型，实际 %T：%v", err, err)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
			}
			if !containsChinese(err.Error()) {
				t.Fatalf("错误信息应为中文：%q", err.Error())
			}
			if events := allEvents(t, h.store); len(events) != 0 {
				t.Fatalf("校验失败不应写入事件，实际写入 %d 条", len(events))
			}
		})
	}
}

func TestCreateRunNormalizesScopeAndDefaults(t *testing.T) {
	eastEight := time.FixedZone("东八区", 8*3600)
	h := newTestHarness(t, harnessOptions{})
	input := validCreateInput()
	input.Allowlist = []string{" Example.COM ", "example.com", "*.Example.ORG", "10.0.0.5/24"}
	input.WindowStart = testBase.Add(-time.Hour).In(eastEight)
	input.WindowEnd = testBase.Add(time.Hour).In(eastEight)
	input.MaxSteps = 0
	input.MaxStepsPerMinute = 0
	run, err := h.svc.CreateRun(context.Background(), input)
	if err != nil {
		t.Fatalf("创建运行失败：%v", err)
	}
	if run.ID != "run-1" {
		t.Fatalf("运行标识应由注入生成器生成：%q", run.ID)
	}
	if run.EngagementID != "eng-001" || !run.Scope.OwnershipVerified || run.Scope.EngagementID != "eng-001" {
		t.Fatalf("运行授权元数据错误：%+v", run)
	}
	if !reflect.DeepEqual(run.Scope.Allowlist, []string{"example.com", "*.example.org", "10.0.0.0/24"}) {
		t.Fatalf("允许列表未归一化去重：%v", run.Scope.Allowlist)
	}
	if run.Scope.MaxSteps != 30 || run.Scope.MaxStepsPerMinute != 5 {
		t.Fatalf("默认额度应用错误：%+v", run.Scope)
	}
	if !run.Scope.Window.Start.Equal(testBase.Add(-time.Hour)) || run.Scope.Window.Start.Location() != time.UTC {
		t.Fatalf("时间窗起点应转换为 UTC：%v", run.Scope.Window.Start)
	}
	if !run.Scope.Window.End.Equal(testBase.Add(time.Hour)) || run.Scope.Window.End.Location() != time.UTC {
		t.Fatalf("时间窗终点应转换为 UTC：%v", run.Scope.Window.End)
	}
	if !run.CreatedAt.Equal(testBase) || !run.Scope.VerifiedAt.Equal(testBase) {
		t.Fatalf("注入时钟未生效：created=%v verified=%v", run.CreatedAt, run.Scope.VerifiedAt)
	}
	if run.Stopped || len(run.Steps) != 0 {
		t.Fatalf("新运行初始状态错误：%+v", run)
	}

	engagementEvents, err := h.store.Load(context.Background(), domain.StreamEngagementPrefix+"eng-001")
	if err != nil {
		t.Fatalf("读取授权事件流失败：%v", err)
	}
	if len(engagementEvents) != 1 || engagementEvents[0].Type != domain.EventEngagementScopeVerified || engagementEvents[0].Version != 1 {
		t.Fatalf("授权事件流错误：%+v", engagementEvents)
	}
	var engagementPayload domain.EngagementScopeVerified
	eventPayload(t, engagementEvents[0], &engagementPayload)
	if engagementPayload.EngagementID != "eng-001" || !engagementPayload.OwnershipVerified || engagementPayload.MaxSteps != 30 || engagementPayload.MaxStepsPerMinute != 5 {
		t.Fatalf("授权事件载荷错误：%+v", engagementPayload)
	}
	if !reflect.DeepEqual(engagementPayload.Allowlist, run.Scope.Allowlist) || !engagementPayload.Window.Start.Equal(run.Scope.Window.Start) || !engagementPayload.VerifiedAt.Equal(testBase) {
		t.Fatalf("授权事件范围快照不一致：%+v", engagementPayload)
	}

	events := runEvents(t, h.store, "run-1")
	if len(events) != 1 || events[0].Type != domain.EventRunCreated || events[0].Version != 1 {
		t.Fatalf("运行流首条事件错误：%+v", events)
	}
	var created domain.RunCreated
	eventPayload(t, events[0], &created)
	if created.RunID != "run-1" || created.EngagementID != "eng-001" || !created.CreatedAt.Equal(testBase) {
		t.Fatalf("运行创建事件载荷错误：%+v", created)
	}
	if !reflect.DeepEqual(created.Scope, run.Scope) {
		t.Fatalf("运行创建事件未携带范围快照：%+v vs %+v", created.Scope, run.Scope)
	}
	loaded := loadRun(t, h, "run-1")
	if !reflect.DeepEqual(loaded.Scope, run.Scope) || !loaded.CreatedAt.Equal(run.CreatedAt) {
		t.Fatalf("水合运行与返回值不一致：%+v", loaded)
	}
}

func TestCreateRunCustomDefaultsAndExplicitValues(t *testing.T) {
	cases := []struct {
		name       string
		defaults   func(*ServiceOptions)
		maxSteps   int
		maxPerMin  int
		ownership  bool
		wantSteps  int
		wantMinute int
	}{
		{
			name:       "自定义默认值应用于零值",
			defaults:   func(opts *ServiceOptions) { opts.DefaultMaxSteps = 7; opts.DefaultMaxStepsPerMinute = 2 },
			maxSteps:   0,
			maxPerMin:  0,
			ownership:  true,
			wantSteps:  7,
			wantMinute: 2,
		},
		{
			name:       "显式值覆盖默认值",
			defaults:   func(opts *ServiceOptions) { opts.DefaultMaxSteps = 7; opts.DefaultMaxStepsPerMinute = 2 },
			maxSteps:   3,
			maxPerMin:  1,
			ownership:  false,
			wantSteps:  3,
			wantMinute: 1,
		},
		{
			name:       "显式上限值一千",
			defaults:   nil,
			maxSteps:   1000,
			maxPerMin:  1000,
			ownership:  true,
			wantSteps:  1000,
			wantMinute: 1000,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, harnessOptions{serviceDefaults: tc.defaults})
			input := validCreateInput()
			input.MaxSteps = tc.maxSteps
			input.MaxStepsPerMinute = tc.maxPerMin
			input.OwnershipVerified = tc.ownership
			run := mustCreateRun(t, h, input)
			if run.Scope.MaxSteps != tc.wantSteps || run.Scope.MaxStepsPerMinute != tc.wantMinute {
				t.Fatalf("额度期望 %d/%d，实际 %d/%d", tc.wantSteps, tc.wantMinute, run.Scope.MaxSteps, run.Scope.MaxStepsPerMinute)
			}
			if run.Scope.OwnershipVerified != tc.ownership {
				t.Fatalf("所有权验证标记应原样记录：%v", run.Scope.OwnershipVerified)
			}
		})
	}
}

func TestProposeStepValidationTable(t *testing.T) {
	cases := []struct {
		name        string
		mutate      func(input *ProposeStepInput)
		errContains string
		wantErr     error
	}{
		{name: "空运行标识", mutate: func(input *ProposeStepInput) { input.RunID = "   " }, errContains: "运行标识不能为空"},
		{name: "运行不存在", mutate: func(input *ProposeStepInput) { input.RunID = "missing" }, wantErr: ErrRunNotFound},
		{name: "空代理标识", mutate: func(input *ProposeStepInput) { input.Agent = "" }, errContains: "代理标识格式无效"},
		{name: "代理标识含空格", mutate: func(input *ProposeStepInput) { input.Agent = "plan ner" }, errContains: "代理标识格式无效"},
		{name: "代理标识含点", mutate: func(input *ProposeStepInput) { input.Agent = "plan.ner" }, errContains: "代理标识格式无效"},
		{name: "代理标识超长", mutate: func(input *ProposeStepInput) { input.Agent = strings.Repeat("a", 33) }, errContains: "代理标识格式无效"},
		{name: "不支持的步骤类型", mutate: func(input *ProposeStepInput) { input.Action = "shell_exec" }, errContains: "不支持的步骤类型"},
		{name: "空步骤类型", mutate: func(input *ProposeStepInput) { input.Action = "" }, errContains: "不支持的步骤类型"},
		{name: "步骤类型大小写敏感", mutate: func(input *ProposeStepInput) { input.Action = "HTTP_BASELINE" }, errContains: "不支持的步骤类型"},
		{name: "空目标", mutate: func(input *ProposeStepInput) { input.Target = "" }, errContains: "目标长度必须在 1 到 253 个字符之间"},
		{name: "目标超长", mutate: func(input *ProposeStepInput) { input.Target = strings.Repeat("a", 254) }, errContains: "目标长度必须在 1 到 253 个字符之间"},
		{name: "空理由", mutate: func(input *ProposeStepInput) { input.Rationale = "" }, errContains: "理由长度必须在 1 到 500 个字符之间"},
		{name: "理由超长", mutate: func(input *ProposeStepInput) { input.Rationale = strings.Repeat("理", 501) }, errContains: "理由长度必须在 1 到 500 个字符之间"},
		{name: "预期信号为空", mutate: func(input *ProposeStepInput) { input.ExpectedSignals = nil }, errContains: "预期信号数量必须在 1 到 5 个之间"},
		{name: "预期信号超过五个", mutate: func(input *ProposeStepInput) { input.ExpectedSignals = []string{"1", "2", "3", "4", "5", "6"} }, errContains: "预期信号数量必须在 1 到 5 个之间"},
		{name: "预期信号含空串", mutate: func(input *ProposeStepInput) { input.ExpectedSignals = []string{"ok", ""} }, errContains: "预期信号长度必须在 1 到 200 个字符之间"},
		{name: "预期信号超长", mutate: func(input *ProposeStepInput) { input.ExpectedSignals = []string{strings.Repeat("信", 201)} }, errContains: "预期信号长度必须在 1 到 200 个字符之间"},
		{name: "修订引用标识超长", mutate: func(input *ProposeStepInput) { input.RevisesStepID = strings.Repeat("s", 129) }, errContains: "修订引用步骤标识长度超过限制"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, harnessOptions{})
			mustCreateRun(t, h, validCreateInput())
			input := validProposal("run-1")
			tc.mutate(&input)
			step, err := h.svc.ProposeStep(context.Background(), input)
			if err == nil {
				t.Fatalf("期望错误，实际成功返回：%+v", step)
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("期望错误 %v，实际 %v", tc.wantErr, err)
				}
			} else {
				if !IsValidationError(err) {
					t.Fatalf("应返回校验错误类型，实际 %T：%v", err, err)
				}
				if !strings.Contains(err.Error(), tc.errContains) {
					t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
				}
			}
			if events := runEvents(t, h.store, "run-1"); len(events) != 1 {
				t.Fatalf("校验失败不应追加事件，实际 %d 条", len(events))
			}
		})
	}
}

func TestProposeStepValidAndRevisesRules(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	input := validProposal("run-1")
	input.ExpectedSignals = []string{"信号甲", "信号乙"}
	step := mustPropose(t, h, input)
	if step.StepID != "step-1" || step.ProposalID != "prop-1" || step.Status != domain.StepStatusProposed {
		t.Fatalf("步骤标识或初始状态错误：%+v", step)
	}
	if step.Agent != "planner" || step.Action != domain.ActionHTTPBaseline || step.Target != "example.com" || step.Rationale != input.Rationale {
		t.Fatalf("步骤字段未正确写入：%+v", step)
	}
	if !step.ProposedAt.Equal(testBase) || step.RevisesStepID != "" || !step.ApprovedAt.IsZero() {
		t.Fatalf("步骤时间或修订字段错误：%+v", step)
	}
	if !reflect.DeepEqual(step.ExpectedSignals, []string{"信号甲", "信号乙"}) {
		t.Fatalf("预期信号错误：%v", step.ExpectedSignals)
	}
	step.ExpectedSignals[0] = "被外部篡改"
	run := loadRun(t, h, "run-1")
	if !reflect.DeepEqual(run.Steps["step-1"].ExpectedSignals, []string{"信号甲", "信号乙"}) {
		t.Fatalf("克隆应隔离外部修改：%v", run.Steps["step-1"].ExpectedSignals)
	}
	if !reflect.DeepEqual(run.StepOrder, []string{"step-1"}) {
		t.Fatalf("步骤顺序错误：%v", run.StepOrder)
	}

	sameAction := validProposal("run-1")
	sameAction.RevisesStepID = "step-1"
	if _, err := h.svc.ProposeStep(context.Background(), sameAction); err == nil || !strings.Contains(err.Error(), "修订提案必须使用与失败步骤不同的基线类型") {
		t.Fatalf("修订使用相同基线类型应被拒绝：%v", err)
	}
	if !IsValidationError(func() error {
		_, err := h.svc.ProposeStep(context.Background(), sameAction)
		return err
	}()) {
		t.Fatal("相同基线类型修订应返回校验错误")
	}

	unknownRevision := validProposal("run-1")
	unknownRevision.Action = domain.ActionDNSBaseline
	unknownRevision.RevisesStepID = "step-999"
	if _, err := h.svc.ProposeStep(context.Background(), unknownRevision); err == nil || !strings.Contains(err.Error(), "修订提案引用的步骤不存在：step-999") {
		t.Fatalf("引用不存在步骤应被拒绝：%v", err)
	}

	revisionInput := validProposal("run-1")
	revisionInput.Action = domain.ActionDNSBaseline
	revisionInput.Target = "api.example.org"
	revisionInput.RevisesStepID = "step-1"
	revision := mustPropose(t, h, revisionInput)
	if revision.StepID != "step-2" || revision.RevisesStepID != "step-1" || revision.Action != domain.ActionDNSBaseline {
		t.Fatalf("修订步骤写入错误：%+v", revision)
	}

	events := runEvents(t, h.store, "run-1")
	if len(events) != 3 {
		t.Fatalf("事件数量期望 3，实际 %d：%v", len(events), eventTypes(events))
	}
	var proposedPayload domain.StepProposed
	eventPayload(t, events[1], &proposedPayload)
	if proposedPayload.RunID != "run-1" || proposedPayload.StepID != "step-1" || proposedPayload.ProposalID != "prop-1" {
		t.Fatalf("步骤提案事件载荷错误：%+v", proposedPayload)
	}
	if !proposedPayload.ProposedAt.Equal(testBase) || len(proposedPayload.ExpectedSignals) != 2 {
		t.Fatalf("步骤提案事件载荷字段错误：%+v", proposedPayload)
	}
	var revisionPayload domain.StepProposed
	eventPayload(t, events[2], &revisionPayload)
	if revisionPayload.RevisesStepID != "step-1" {
		t.Fatalf("修订步骤事件未记录修订引用：%+v", revisionPayload)
	}
}

func TestProposeStepBoundaryLengths(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	input := validProposal("run-1")
	input.Target = strings.Repeat("t", 253)
	input.Rationale = strings.Repeat("理", 500)
	input.ExpectedSignals = []string{
		strings.Repeat("甲", 200),
		strings.Repeat("乙", 200),
		strings.Repeat("丙", 200),
		strings.Repeat("丁", 200),
		strings.Repeat("戊", 200),
	}
	step := mustPropose(t, h, input)
	if len(step.Target) != 253 || len([]rune(step.Rationale)) != 500 || len(step.ExpectedSignals) != 5 {
		t.Fatalf("边界长度字段错误：%+v", step)
	}
	for _, signal := range step.ExpectedSignals {
		if len([]rune(signal)) != 200 {
			t.Fatalf("边界信号长度错误：%d", len([]rune(signal)))
		}
	}
}

func TestApproveStepPolicyTable(t *testing.T) {
	cases := []struct {
		name            string
		target          string
		mutateInput     func(input *CreateRunInput)
		wantApproved    bool
		wantReason      string
		wantApprovedCnt int
		wantRecent      int
	}{
		{name: "精确域名通过", target: "example.com", wantApproved: true, wantApprovedCnt: 1, wantRecent: 1},
		{name: "大小写与尾点归一化通过", target: "EXAMPLE.COM.", wantApproved: true, wantApprovedCnt: 1, wantRecent: 1},
		{name: "通配子域通过", target: "api.example.org", wantApproved: true, wantApprovedCnt: 1, wantRecent: 1},
		{name: "多级通配子域通过", target: "v2.api.example.org", wantApproved: true, wantApprovedCnt: 1, wantRecent: 1},
		{name: "CIDR内网地址通过", target: "10.20.30.40", wantApproved: true, wantApprovedCnt: 1, wantRecent: 1},
		{name: "目标越界拒绝", target: "outside.example.net", wantReason: domain.ReasonTargetNotAllowed},
		{name: "通配不匹配根域", target: "example.org", wantReason: domain.ReasonTargetNotAllowed},
		{name: "精确域名不匹配子域", target: "sub.example.com", wantReason: domain.ReasonTargetNotAllowed},
		{name: "非法目标格式拒绝", target: "http://example.com/path", wantReason: domain.ReasonInvalidTarget},
		{
			name:        "未验证所有权拒绝",
			target:      "example.com",
			mutateInput: func(input *CreateRunInput) { input.OwnershipVerified = false },
			wantReason:  domain.ReasonOwnershipUnverified,
		},
		{
			name:        "未验证所有权优先于允许列表",
			target:      "outside.example.net",
			mutateInput: func(input *CreateRunInput) { input.OwnershipVerified = false },
			wantReason:  domain.ReasonOwnershipUnverified,
		},
		{
			name:   "时间窗已过期拒绝",
			target: "example.com",
			mutateInput: func(input *CreateRunInput) {
				input.WindowStart = testBase.Add(-3 * time.Hour)
				input.WindowEnd = testBase.Add(-time.Hour)
			},
			wantReason: domain.ReasonOutsideTimeWindow,
		},
		{
			name:   "时间窗尚未开始拒绝",
			target: "example.com",
			mutateInput: func(input *CreateRunInput) {
				input.WindowStart = testBase.Add(time.Hour)
				input.WindowEnd = testBase.Add(2 * time.Hour)
			},
			wantReason: domain.ReasonOutsideTimeWindow,
		},
		{
			name:   "时间窗结束瞬间拒绝",
			target: "example.com",
			mutateInput: func(input *CreateRunInput) {
				input.WindowStart = testBase.Add(-time.Hour)
				input.WindowEnd = testBase
			},
			wantReason: domain.ReasonOutsideTimeWindow,
		},
		{
			name:   "时间窗开始瞬间通过",
			target: "example.com",
			mutateInput: func(input *CreateRunInput) {
				input.WindowStart = testBase
				input.WindowEnd = testBase.Add(time.Hour)
			},
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestHarness(t, harnessOptions{})
			createInput := validCreateInput()
			if tc.mutateInput != nil {
				tc.mutateInput(&createInput)
			}
			mustCreateRun(t, h, createInput)
			proposal := validProposal("run-1")
			proposal.Target = tc.target
			step := mustPropose(t, h, proposal)
			decided := mustApprove(t, h, "run-1", step.StepID)
			run := loadRun(t, h, "run-1")
			if run.Stopped {
				t.Fatalf("该判定不应终止运行：%+v", run)
			}
			if h.svc.RunContext("run-1").Err() != nil {
				t.Fatal("该判定不应取消运行上下文")
			}
			events := runEvents(t, h.store, "run-1")
			if tc.wantApproved {
				if decided.Status != domain.StepStatusApproved || decided.ReasonCode != "" {
					t.Fatalf("期望批准，实际 %s（%s）", decided.Status, decided.ReasonCode)
				}
				if !decided.ApprovedAt.Equal(testBase) || !decided.RejectedAt.IsZero() {
					t.Fatalf("批准时间字段错误：%+v", decided)
				}
				if decided.Gate.Result != "approved" || decided.Gate.ApprovedCount != tc.wantApprovedCnt || decided.Gate.ApprovalsLastMinute != tc.wantRecent {
					t.Fatalf("闸门摘要错误：%+v", decided.Gate)
				}
				if decided.Gate.MaxSteps != createInput.MaxSteps || decided.Gate.MaxStepsPerMinute != createInput.MaxStepsPerMinute || !decided.Gate.CheckedAt.Equal(testBase) {
					t.Fatalf("闸门摘要额度字段错误：%+v", decided.Gate)
				}
				if got := eventTypes(events); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventStepProposed, domain.EventStepApproved}) {
					t.Fatalf("批准事件序列错误：%v", got)
				}
			} else {
				if decided.Status != domain.StepStatusRejected || decided.ReasonCode != tc.wantReason {
					t.Fatalf("期望拒绝原因 %q，实际状态 %s 原因 %q（%s）", tc.wantReason, decided.Status, decided.ReasonCode, decided.ReasonZh)
				}
				if !containsChinese(decided.ReasonZh) || decided.ReasonZh == "" {
					t.Fatalf("拒绝原因必须为中文：%q", decided.ReasonZh)
				}
				if !decided.RejectedAt.Equal(testBase) || !decided.ApprovedAt.IsZero() {
					t.Fatalf("拒绝时间字段错误：%+v", decided)
				}
				if decided.Gate != (domain.GateSummary{}) {
					t.Fatalf("拒绝时不应填写闸门批准摘要：%+v", decided.Gate)
				}
				if got := eventTypes(events); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventStepProposed, domain.EventStepRejected}) {
					t.Fatalf("拒绝事件序列错误：%v", got)
				}
				var rejectedPayload domain.StepRejected
				eventPayload(t, events[2], &rejectedPayload)
				if rejectedPayload.ReasonCode != tc.wantReason || rejectedPayload.ReasonZh != decided.ReasonZh || rejectedPayload.RejectedAt.UTC().IsZero() {
					t.Fatalf("拒绝事件载荷错误：%+v", rejectedPayload)
				}
			}
			again := mustApprove(t, h, "run-1", step.StepID)
			if again.Status != decided.Status || again.ReasonCode != decided.ReasonCode {
				t.Fatalf("重复审批应幂等返回原判定：%+v", again)
			}
			if len(runEvents(t, h.store, "run-1")) != len(events) {
				t.Fatal("重复审批不应追加事件")
			}
		})
	}
}

func TestApproveStepInvalidInputs(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	cases := []struct {
		name        string
		runID       string
		stepID      string
		wantErr     error
		errContains string
	}{
		{name: "空运行标识", runID: "  ", stepID: "step-1", errContains: "运行标识和步骤标识不能为空"},
		{name: "空步骤标识", runID: "run-1", stepID: " ", errContains: "运行标识和步骤标识不能为空"},
		{name: "运行不存在", runID: "missing", stepID: "step-1", wantErr: ErrRunNotFound},
		{name: "步骤不存在", runID: "run-1", stepID: "step-404", wantErr: ErrStepNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			step, err := h.svc.ApproveStep(context.Background(), tc.runID, tc.stepID)
			if err == nil {
				t.Fatalf("期望错误，实际返回：%+v", step)
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("期望错误 %v，实际 %v", tc.wantErr, err)
				}
				return
			}
			if !IsValidationError(err) || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望校验错误包含 %q，实际 %v", tc.errContains, err)
			}
		})
	}
}

func TestApproveStepQuotaExhaustedTerminatesRun(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	input := validCreateInput()
	input.MaxSteps = 1
	mustCreateRun(t, h, input)
	first := mustPropose(t, h, validProposal("run-1"))
	secondInput := validProposal("run-1")
	secondInput.Action = domain.ActionDNSBaseline
	second := mustPropose(t, h, secondInput)
	thirdInput := validProposal("run-1")
	thirdInput.Action = domain.ActionTLSBaseline
	third := mustPropose(t, h, thirdInput)

	approved := mustApprove(t, h, "run-1", first.StepID)
	if approved.Status != domain.StepStatusApproved {
		t.Fatalf("第一步应获批准：%+v", approved)
	}
	rejectedSecond := mustApprove(t, h, "run-1", second.StepID)
	if rejectedSecond.Status != domain.StepStatusRejected || rejectedSecond.ReasonCode != domain.ReasonQuotaExhausted {
		t.Fatalf("额度耗尽应拒绝第二步：%+v", rejectedSecond)
	}
	if !containsChinese(rejectedSecond.ReasonZh) || !strings.Contains(rejectedSecond.ReasonZh, "额度") {
		t.Fatalf("额度拒绝原因应为中文：%q", rejectedSecond.ReasonZh)
	}
	run := loadRun(t, h, "run-1")
	if !run.Stopped || run.StopReason != domain.StopReasonBudgetExhausted || !run.StoppedAt.Equal(testBase) {
		t.Fatalf("额度耗尽应终止运行：%+v", run)
	}
	if !errors.Is(h.svc.RunContext("run-1").Err(), context.Canceled) {
		t.Fatal("额度耗尽应取消运行上下文")
	}
	events := runEvents(t, h.store, "run-1")
	tail := eventTypes(events)
	if !reflect.DeepEqual(tail[len(tail)-2:], []string{domain.EventStepRejected, domain.EventRunStopped}) {
		t.Fatalf("额度耗尽应依次追加拒绝与终止事件：%v", tail)
	}
	var stoppedPayload domain.RunStopped
	eventPayload(t, events[len(events)-1], &stoppedPayload)
	if stoppedPayload.RunID != "run-1" || stoppedPayload.Reason != domain.StopReasonBudgetExhausted || !stoppedPayload.StoppedAt.Equal(testBase) {
		t.Fatalf("终止事件载荷错误：%+v", stoppedPayload)
	}
	rejectedThird := mustApprove(t, h, "run-1", third.StepID)
	if rejectedThird.Status != domain.StepStatusRejected || rejectedThird.ReasonCode != domain.ReasonQuotaExhausted {
		t.Fatalf("已终止运行中的待审步骤应记录额度拒绝：%+v", rejectedThird)
	}
	if countType(runEvents(t, h.store, "run-1"), domain.EventRunStopped) != 1 {
		t.Fatal("终止事件只应追加一次")
	}
	if _, err := h.svc.ProposeStep(context.Background(), validProposal("run-1")); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("已终止运行不应再接受提案：%v", err)
	}
	if err := h.svc.CompleteStep(context.Background(), CompleteStepInput{RunID: "run-1", StepID: first.StepID, Receipt: domain.Receipt{Status: "ok", Simulated: true}}); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("已终止运行不应再写入回执：%v", err)
	}
}

func TestApproveStepRateLimitWindow(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	input := validCreateInput()
	input.MaxSteps = 10
	input.MaxStepsPerMinute = 1
	mustCreateRun(t, h, input)
	first := mustPropose(t, h, validProposal("run-1"))
	second := mustPropose(t, h, validProposal("run-1"))

	if got := mustApprove(t, h, "run-1", first.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("第一步应获批准：%+v", got)
	}
	limited := mustApprove(t, h, "run-1", second.StepID)
	if limited.Status != domain.StepStatusRejected || limited.ReasonCode != domain.ReasonRateLimited {
		t.Fatalf("超出每分钟速率应拒绝：%+v", limited)
	}
	if !containsChinese(limited.ReasonZh) || !strings.Contains(limited.ReasonZh, "每分钟") {
		t.Fatalf("速率拒绝原因应为中文：%q", limited.ReasonZh)
	}
	run := loadRun(t, h, "run-1")
	if run.Stopped {
		t.Fatal("速率限制只拒绝当前步骤，不应终止运行")
	}
	if len(run.Approvals) != 1 {
		t.Fatalf("批准计数应保持 1：%d", len(run.Approvals))
	}
	if h.svc.RunContext("run-1").Err() != nil {
		t.Fatal("速率限制不应取消运行上下文")
	}
	h.clock.Advance(61 * time.Second)
	third := mustPropose(t, h, validProposal("run-1"))
	approvedLater := mustApprove(t, h, "run-1", third.StepID)
	if approvedLater.Status != domain.StepStatusApproved {
		t.Fatalf("速率窗口滑过后应允许批准：%+v", approvedLater)
	}
	if approvedLater.Gate.ApprovedCount != 2 || approvedLater.Gate.ApprovalsLastMinute != 1 {
		t.Fatalf("滑窗后闸门摘要错误：%+v", approvedLater.Gate)
	}
	if approvedLater.Gate.CheckedAt.Location() != time.UTC {
		t.Fatalf("闸门检查时间应为 UTC：%v", approvedLater.Gate.CheckedAt)
	}
}

func TestApproveStepOnStoppedRunMapsStopReason(t *testing.T) {
	t.Run("停机原因映射为运行已终止", func(t *testing.T) {
		h := newTestHarness(t, harnessOptions{})
		mustCreateRun(t, h, validCreateInput())
		step := mustPropose(t, h, validProposal("run-1"))
		stopped, err := h.svc.StopActiveRuns(context.Background(), domain.StopReasonShutdown)
		if err != nil || stopped != 1 {
			t.Fatalf("停止活跃运行失败：stopped=%d err=%v", stopped, err)
		}
		decided := mustApprove(t, h, "run-1", step.StepID)
		if decided.Status != domain.StepStatusRejected || decided.ReasonCode != domain.ReasonRunStopped {
			t.Fatalf("停机后待审步骤应映射为 run_stopped：%+v", decided)
		}
		if !containsChinese(decided.ReasonZh) || !strings.Contains(decided.ReasonZh, "运行已终止") {
			t.Fatalf("停机拒绝原因错误：%q", decided.ReasonZh)
		}
		events := runEvents(t, h.store, "run-1")
		if got := eventTypes(events); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventStepProposed, domain.EventRunStopped, domain.EventStepRejected}) {
			t.Fatalf("停机后待审步骤事件序列错误：%v", got)
		}
	})
	t.Run("Kill switch原因映射为kill_switch", func(t *testing.T) {
		h := newTestHarness(t, harnessOptions{})
		mustCreateRun(t, h, validCreateInput())
		step := mustPropose(t, h, validProposal("run-1"))
		stopped, err := h.svc.TriggerKillSwitch(context.Background(), "run-1")
		if err != nil || stopped != 1 {
			t.Fatalf("触发单运行 Kill switch 失败：stopped=%d err=%v", stopped, err)
		}
		decided := mustApprove(t, h, "run-1", step.StepID)
		if decided.Status != domain.StepStatusRejected || decided.ReasonCode != domain.ReasonKillSwitch {
			t.Fatalf("Kill switch 后待审步骤应映射为 kill_switch：%+v", decided)
		}
		if !strings.Contains(decided.ReasonZh, "Kill switch") {
			t.Fatalf("Kill switch 拒绝原因错误：%q", decided.ReasonZh)
		}
		if countType(runEvents(t, h.store, "run-1"), domain.EventStepRejected) != 1 {
			t.Fatal("应追加一条步骤拒绝事件")
		}
		approveAgain := mustApprove(t, h, "run-1", step.StepID)
		if approveAgain.Status != domain.StepStatusRejected || approveAgain.ReasonCode != domain.ReasonKillSwitch {
			t.Fatalf("重复审批幂等失败：%+v", approveAgain)
		}
		if countType(runEvents(t, h.store, "run-1"), domain.EventStepRejected) != 1 {
			t.Fatal("重复审批不应重复追加拒绝事件")
		}
	})
}

func TestRecordCorrelationValidationTable(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	completed := addCompletedStep(t, h, "run-1", domain.ActionHTTPBaseline, "example.com")
	proposed := mustPropose(t, h, validProposal("run-1"))
	window := domain.Window{Start: testBase, End: testBase.Add(2 * time.Minute)}
	makeInput := func() CorrelationInput {
		return CorrelationInput{RunID: "run-1", StepID: completed.StepID, AlertIDs: []string{"a"}, Classification: domain.ClassificationDetected, Window: window}
	}
	cases := []struct {
		name        string
		mutate      func(input *CorrelationInput)
		errContains string
		wantErr     error
	}{
		{name: "非法分类", mutate: func(input *CorrelationInput) { input.Classification = "unknown" }, errContains: "关联分类无效"},
		{name: "空分类", mutate: func(input *CorrelationInput) { input.Classification = "" }, errContains: "关联分类无效"},
		{name: "空运行标识", mutate: func(input *CorrelationInput) { input.RunID = "  " }, errContains: "运行标识和步骤标识不能为空"},
		{name: "空步骤标识", mutate: func(input *CorrelationInput) { input.StepID = "" }, errContains: "运行标识和步骤标识不能为空"},
		{name: "窗口起点为空", mutate: func(input *CorrelationInput) { input.Window.Start = time.Time{} }, errContains: "关联窗口无效"},
		{name: "窗口终点为空", mutate: func(input *CorrelationInput) { input.Window.End = time.Time{} }, errContains: "关联窗口无效"},
		{name: "窗口终点早于起点", mutate: func(input *CorrelationInput) { input.Window.End = input.Window.Start.Add(-time.Nanosecond) }, errContains: "关联窗口无效"},
		{name: "运行不存在", mutate: func(input *CorrelationInput) { input.RunID = "missing" }, wantErr: ErrRunNotFound},
		{name: "步骤不存在", mutate: func(input *CorrelationInput) { input.StepID = "step-404" }, wantErr: ErrStepNotFound},
		{name: "步骤尚未完成", mutate: func(input *CorrelationInput) { input.StepID = proposed.StepID }, errContains: "步骤尚未完成，无法记录关联结果"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(runEvents(t, h.store, "run-1"))
			input := makeInput()
			tc.mutate(&input)
			err := h.svc.RecordCorrelation(context.Background(), input)
			if err == nil {
				t.Fatal("期望错误，实际记录成功")
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("期望错误 %v，实际 %v", tc.wantErr, err)
				}
			} else if !IsValidationError(err) || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望校验错误包含 %q，实际 %v", tc.errContains, err)
			}
			if after := len(runEvents(t, h.store, "run-1")); after != before {
				t.Fatalf("失败记录不应追加事件：%d -> %d", before, after)
			}
		})
	}
}

func TestRecordCorrelationUpdatesAndIdempotence(t *testing.T) {
	eastEight := time.FixedZone("东八区", 8*3600)
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	completed := addCompletedStep(t, h, "run-1", domain.ActionHTTPBaseline, "example.com")
	window := domain.Window{Start: testBase, End: testBase.Add(2 * time.Minute)}
	err := h.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          "run-1",
		StepID:         completed.StepID,
		AlertIDs:       []string{"b", "a", "a", "b"},
		Classification: domain.ClassificationNoisy,
		Window:         domain.Window{Start: window.Start.In(eastEight), End: window.End.In(eastEight)},
	})
	if err != nil {
		t.Fatalf("记录关联失败：%v", err)
	}
	run := loadRun(t, h, "run-1")
	step := run.Steps[completed.StepID]
	if step.Correlation == nil {
		t.Fatal("步骤缺少关联结果")
	}
	if step.Correlation.Classification != domain.ClassificationNoisy || !reflect.DeepEqual(step.Correlation.AlertIDs, []string{"a", "b"}) {
		t.Fatalf("关联分类或警报未去重排序：%+v", step.Correlation)
	}
	if !step.Correlation.Window.Start.Equal(testBase) || step.Correlation.Window.Start.Location() != time.UTC || !step.Correlation.Window.End.Equal(testBase.Add(2*time.Minute)) || step.Correlation.Window.End.Location() != time.UTC {
		t.Fatalf("关联窗口应归一化为 UTC：%+v", step.Correlation.Window)
	}
	if !step.Correlation.CorrelatedAt.Equal(testBase) {
		t.Fatalf("关联时间应使用注入时钟：%v", step.Correlation.CorrelatedAt)
	}
	events := runEvents(t, h.store, "run-1")
	if events[len(events)-1].Type != domain.EventTelemetryCorrelated {
		t.Fatalf("应追加关联事件：%v", eventTypes(events))
	}
	var correlated domain.TelemetryCorrelated
	eventPayload(t, events[len(events)-1], &correlated)
	if correlated.RunID != "run-1" || correlated.StepID != completed.StepID || correlated.Classification != domain.ClassificationNoisy || !reflect.DeepEqual(correlated.AlertIDs, []string{"a", "b"}) {
		t.Fatalf("关联事件载荷错误：%+v", correlated)
	}
	if !correlated.Window.Start.Equal(testBase) || !correlated.Window.End.Equal(testBase.Add(2*time.Minute)) || !correlated.CorrelatedAt.Equal(testBase) {
		t.Fatalf("关联事件时间字段错误：%+v", correlated)
	}
	before := len(events)
	err = h.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          "run-1",
		StepID:         completed.StepID,
		AlertIDs:       []string{"a", "b"},
		Classification: domain.ClassificationNoisy,
		Window:         window,
	})
	if err != nil {
		t.Fatalf("重复记录关联失败：%v", err)
	}
	if after := len(runEvents(t, h.store, "run-1")); after != before {
		t.Fatalf("相同关联结果不应追加事件：%d -> %d", before, after)
	}

	h.clock.Advance(5 * time.Second)
	err = h.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          "run-1",
		StepID:         completed.StepID,
		AlertIDs:       []string{"z"},
		Classification: domain.ClassificationDetected,
		Window:         window,
	})
	if err != nil {
		t.Fatalf("更新关联失败：%v", err)
	}
	step = loadRun(t, h, "run-1").Steps[completed.StepID]
	if step.Correlation.Classification != domain.ClassificationDetected || !reflect.DeepEqual(step.Correlation.AlertIDs, []string{"z"}) {
		t.Fatalf("关联分类未更新：%+v", step.Correlation)
	}
	if !step.Correlation.CorrelatedAt.Equal(testBase.Add(5 * time.Second)) {
		t.Fatalf("更新后的关联时间错误：%v", step.Correlation.CorrelatedAt)
	}
	if len(runEvents(t, h.store, "run-1")) != before+1 {
		t.Fatal("分类变化应追加一条关联事件")
	}

	h.clock.Advance(5 * time.Second)
	err = h.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          "run-1",
		StepID:         completed.StepID,
		AlertIDs:       nil,
		Classification: domain.ClassificationMissed,
		Window:         window,
	})
	if err != nil {
		t.Fatalf("记录漏检失败：%v", err)
	}
	step = loadRun(t, h, "run-1").Steps[completed.StepID]
	if step.Correlation.AlertIDs == nil || len(step.Correlation.AlertIDs) != 0 {
		t.Fatalf("空警报列表应为非 nil 空切片：%#v", step.Correlation.AlertIDs)
	}
	zeroWindow := domain.Window{Start: testBase, End: testBase}
	err = h.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          "run-1",
		StepID:         completed.StepID,
		AlertIDs:       []string{},
		Classification: domain.ClassificationMissed,
		Window:         zeroWindow,
	})
	if err != nil {
		t.Fatalf("零长度关联窗口应被接受：%v", err)
	}
	step = loadRun(t, h, "run-1").Steps[completed.StepID]
	if !step.Correlation.Window.Start.Equal(testBase) || !step.Correlation.Window.End.Equal(testBase) {
		t.Fatalf("零长度窗口未记录：%+v", step.Correlation.Window)
	}
}

func TestCompleteStepValidationTable(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	proposed := mustPropose(t, h, validProposal("run-1"))
	approvedInput := validProposal("run-1")
	approvedInput.Action = domain.ActionDNSBaseline
	approvedStep := mustPropose(t, h, approvedInput)
	if got := mustApprove(t, h, "run-1", approvedStep.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("准备步骤批准失败：%+v", got)
	}
	rejectedInput := validProposal("run-1")
	rejectedInput.Action = domain.ActionTLSBaseline
	rejectedInput.Target = "outside.example.net"
	rejectedStep := mustPropose(t, h, rejectedInput)
	if got := mustApprove(t, h, "run-1", rejectedStep.StepID); got.Status != domain.StepStatusRejected {
		t.Fatalf("准备步骤拒绝失败：%+v", got)
	}
	base := func() CompleteStepInput {
		return CompleteStepInput{
			RunID:  "run-1",
			StepID: approvedStep.StepID,
			Receipt: domain.Receipt{
				Status:    "ok",
				ElapsedMS: 12,
				Simulated: true,
			},
		}
	}
	cases := []struct {
		name        string
		mutate      func(input *CompleteStepInput)
		errContains string
		wantErr     error
	}{
		{name: "空运行标识", mutate: func(input *CompleteStepInput) { input.RunID = "  " }, errContains: "运行标识和步骤标识不能为空"},
		{name: "空步骤标识", mutate: func(input *CompleteStepInput) { input.StepID = "" }, errContains: "运行标识和步骤标识不能为空"},
		{name: "真实回执缺少工具名", mutate: func(input *CompleteStepInput) { input.Receipt.Simulated = false }, errContains: "真实回执必须携带工具名"},
		{name: "真实回执状态无效", mutate: func(input *CompleteStepInput) {
			input.Receipt.Simulated = false
			input.Receipt.Tool = "nmap"
			input.Receipt.Status = "崩溃"
		}, errContains: "真实回执状态无效"},
		{name: "真实回执哈希长度错误", mutate: func(input *CompleteStepInput) {
			input.Receipt.Simulated = false
			input.Receipt.Tool = "nmap"
			input.Receipt.OutputHash = "abc"
		}, errContains: "真实回执输出哈希必须为 64 位十六进制"},
		{name: "空回执状态", mutate: func(input *CompleteStepInput) { input.Receipt.Status = "   " }, errContains: "回执状态长度必须在 1 到 32 个字符之间"},
		{name: "回执状态超长", mutate: func(input *CompleteStepInput) { input.Receipt.Status = strings.Repeat("错", 33) }, errContains: "回执状态长度必须在 1 到 32 个字符之间"},
		{name: "回执耗时为负", mutate: func(input *CompleteStepInput) { input.Receipt.ElapsedMS = -1 }, errContains: "回执耗时不能为负数"},
		{name: "运行不存在", mutate: func(input *CompleteStepInput) { input.RunID = "missing" }, wantErr: ErrRunNotFound},
		{name: "步骤不存在", mutate: func(input *CompleteStepInput) { input.StepID = "step-404" }, wantErr: ErrStepNotFound},
		{name: "待审步骤不能完成", mutate: func(input *CompleteStepInput) { input.StepID = proposed.StepID }, errContains: "步骤状态不允许写入完成回执：proposed"},
		{name: "已拒绝步骤不能完成", mutate: func(input *CompleteStepInput) { input.StepID = rejectedStep.StepID }, errContains: "步骤状态不允许写入完成回执：rejected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(runEvents(t, h.store, "run-1"))
			input := base()
			tc.mutate(&input)
			err := h.svc.CompleteStep(context.Background(), input)
			if err == nil {
				t.Fatal("期望错误，实际写入成功")
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("期望错误 %v，实际 %v", tc.wantErr, err)
				}
			} else if !IsValidationError(err) || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望校验错误包含 %q，实际 %v", tc.errContains, err)
			}
			if after := len(runEvents(t, h.store, "run-1")); after != before {
				t.Fatalf("失败写入不应追加事件：%d -> %d", before, after)
			}
		})
	}

	input := base()
	input.Receipt.Status = "degraded"
	input.Receipt.ElapsedMS = 99
	if err := h.svc.CompleteStep(context.Background(), input); err != nil {
		t.Fatalf("合法模拟回执写入失败：%v", err)
	}
	step := loadRun(t, h, "run-1").Steps[approvedStep.StepID]
	if step.Status != domain.StepStatusCompleted || !step.CompletedAt.Equal(testBase) || step.Receipt == nil {
		t.Fatalf("步骤完成状态错误：%+v", step)
	}
	if step.Receipt.Status != "degraded" || step.Receipt.ElapsedMS != 99 || !step.Receipt.Simulated {
		t.Fatalf("回执内容错误：%+v", step.Receipt)
	}
	events := runEvents(t, h.store, "run-1")
	var completedPayload domain.StepCompleted
	eventPayload(t, events[len(events)-1], &completedPayload)
	if completedPayload.RunID != "run-1" || completedPayload.StepID != approvedStep.StepID || !completedPayload.CompletedAt.Equal(testBase) || completedPayload.Receipt.Status != "degraded" || !completedPayload.Receipt.Simulated {
		t.Fatalf("完成事件载荷错误：%+v", completedPayload)
	}
	if err := h.svc.CompleteStep(context.Background(), base()); err == nil || !strings.Contains(err.Error(), "步骤状态不允许写入完成回执：completed") {
		t.Fatalf("已完成步骤不应再写回执：%v", err)
	}
}

func TestCompleteStepOnStoppedRun(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, validProposal("run-1"))
	if got := mustApprove(t, h, "run-1", step.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("批准失败：%+v", got)
	}
	if _, err := h.svc.StopActiveRuns(context.Background(), domain.StopReasonManual); err != nil {
		t.Fatalf("手动终止失败：%v", err)
	}
	err := h.svc.CompleteStep(context.Background(), CompleteStepInput{
		RunID:   "run-1",
		StepID:  step.StepID,
		Receipt: domain.Receipt{Status: "ok", ElapsedMS: 1, Simulated: true},
	})
	if !errors.Is(err, ErrRunStopped) {
		t.Fatalf("已终止运行不应写入完成回执：%v", err)
	}
	if got := loadRun(t, h, "run-1").Steps[step.StepID].Status; got != domain.StepStatusApproved {
		t.Fatalf("在途步骤状态应保持 approved：%s", got)
	}
}

func TestImportTelemetryValidationTable(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	base := func() ImportTelemetryInput {
		return ImportTelemetryInput{
			RunID:      "run-1",
			AlertID:    "alert-1",
			ObservedAt: testBase,
			Source:     "siem",
			Rule:       "rule-1",
			Message:    "背景警报",
		}
	}
	cases := []struct {
		name        string
		mutate      func(input *ImportTelemetryInput)
		errContains string
		wantErr     error
	}{
		{name: "空运行标识", mutate: func(input *ImportTelemetryInput) { input.RunID = "   " }, errContains: "运行标识不能为空"},
		{name: "空警报标识", mutate: func(input *ImportTelemetryInput) { input.AlertID = "" }, errContains: "警报标识格式无效"},
		{name: "警报标识含空格", mutate: func(input *ImportTelemetryInput) { input.AlertID = "alert 1" }, errContains: "警报标识格式无效"},
		{name: "警报标识含斜杠", mutate: func(input *ImportTelemetryInput) { input.AlertID = "alert/1" }, errContains: "警报标识格式无效"},
		{name: "警报标识超长", mutate: func(input *ImportTelemetryInput) { input.AlertID = strings.Repeat("a", 129) }, errContains: "警报标识格式无效"},
		{name: "步骤标识非法", mutate: func(input *ImportTelemetryInput) { input.StepID = "step/1" }, errContains: "步骤标识格式无效"},
		{name: "步骤标识超长", mutate: func(input *ImportTelemetryInput) { input.StepID = strings.Repeat("s", 129) }, errContains: "步骤标识格式无效"},
		{name: "观测时间为空", mutate: func(input *ImportTelemetryInput) { input.ObservedAt = time.Time{} }, errContains: "观测时间不能为空"},
		{name: "来源为空", mutate: func(input *ImportTelemetryInput) { input.Source = "  " }, errContains: "遥测来源长度必须在 1 到 128 个字符之间"},
		{name: "来源超长", mutate: func(input *ImportTelemetryInput) { input.Source = strings.Repeat("来", 129) }, errContains: "遥测来源长度必须在 1 到 128 个字符之间"},
		{name: "规则为空", mutate: func(input *ImportTelemetryInput) { input.Rule = " " }, errContains: "遥测规则名称长度必须在 1 到 128 个字符之间"},
		{name: "规则超长", mutate: func(input *ImportTelemetryInput) { input.Rule = strings.Repeat("规", 129) }, errContains: "遥测规则名称长度必须在 1 到 128 个字符之间"},
		{name: "消息超长", mutate: func(input *ImportTelemetryInput) { input.Message = strings.Repeat("消", 1001) }, errContains: "遥测消息长度不能超过 1000 个字符"},
		{name: "运行不存在", mutate: func(input *ImportTelemetryInput) { input.RunID = "missing" }, wantErr: ErrRunNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := len(runEvents(t, h.store, "run-1"))
			input := base()
			tc.mutate(&input)
			result, err := h.svc.ImportTelemetry(context.Background(), input)
			if err == nil {
				t.Fatalf("期望错误，实际成功返回：%+v", result)
			}
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("期望错误 %v，实际 %v", tc.wantErr, err)
				}
			} else if !IsValidationError(err) || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("期望校验错误包含 %q，实际 %v", tc.errContains, err)
			}
			if after := len(runEvents(t, h.store, "run-1")); after != before {
				t.Fatalf("失败导入不应追加事件：%d -> %d", before, after)
			}
		})
	}
}

func TestImportTelemetryValidAndDuplicate(t *testing.T) {
	eastEight := time.FixedZone("东八区", 8*3600)
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	observedLocal := testBase.Add(30 * time.Second).In(eastEight)
	input := ImportTelemetryInput{
		RunID:      "run-1",
		AlertID:    "a.b_c:d-1",
		StepID:     "step-unknown",
		ObservedAt: observedLocal,
		Source:     strings.Repeat("来", 128),
		Rule:       strings.Repeat("规", 128),
		Message:    strings.Repeat("消", 1000),
	}
	result, err := h.svc.ImportTelemetry(context.Background(), input)
	if err != nil {
		t.Fatalf("导入遥测失败：%v", err)
	}
	if result.AlertID != "a.b_c:d-1" || result.Duplicate {
		t.Fatalf("首次导入结果错误：%+v", result)
	}
	run := loadRun(t, h, "run-1")
	alert, exists := run.Alerts["a.b_c:d-1"]
	if !exists {
		t.Fatal("导入的警报未写入运行状态")
	}
	if !alert.ObservedAt.Equal(testBase.Add(30*time.Second)) || alert.ObservedAt.Location() != time.UTC {
		t.Fatalf("观测时间应转换为 UTC：%v", alert.ObservedAt)
	}
	if alert.StepID != "step-unknown" || alert.Source != input.Source || alert.Rule != input.Rule || alert.Message != input.Message {
		t.Fatalf("警报字段错误：%+v", alert)
	}
	events := runEvents(t, h.store, "run-1")
	if len(events) != 2 || events[1].Type != domain.EventTelemetryImported {
		t.Fatalf("应追加遥测导入事件：%v", eventTypes(events))
	}
	var imported domain.TelemetryImported
	eventPayload(t, events[1], &imported)
	if imported.RunID != "run-1" || imported.AlertID != "a.b_c:d-1" || imported.StepID != "step-unknown" || !imported.ObservedAt.Equal(testBase.Add(30*time.Second)) {
		t.Fatalf("遥测导入事件载荷错误：%+v", imported)
	}

	duplicateInput := input
	duplicateInput.ObservedAt = testBase.Add(time.Hour)
	duplicateInput.Message = "同一警报的二次上报"
	duplicate, err := h.svc.ImportTelemetry(context.Background(), duplicateInput)
	if err != nil {
		t.Fatalf("重复导入不应报错：%v", err)
	}
	if !duplicate.Duplicate || duplicate.AlertID != "a.b_c:d-1" {
		t.Fatalf("重复导入结果错误：%+v", duplicate)
	}
	if len(runEvents(t, h.store, "run-1")) != 2 {
		t.Fatal("重复导入不应追加事件")
	}
}

func TestRejectBeforeExecution(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	proposed := mustPropose(t, h, validProposal("run-1"))
	approvedInput := validProposal("run-1")
	approvedInput.Action = domain.ActionDNSBaseline
	approved := mustPropose(t, h, approvedInput)
	if got := mustApprove(t, h, "run-1", approved.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("批准失败：%+v", got)
	}
	before := len(runEvents(t, h.store, "run-1"))
	if err := h.svc.RejectBeforeExecution(context.Background(), "run-1", approved.StepID); err != nil {
		t.Fatalf("执行前拒绝失败：%v", err)
	}
	step := loadRun(t, h, "run-1").Steps[approved.StepID]
	if step.Status != domain.StepStatusRejected || step.ReasonCode != domain.ReasonOutsideTimeWindow || !containsChinese(step.ReasonZh) || !strings.Contains(step.ReasonZh, "执行前复核") {
		t.Fatalf("执行前拒绝结果错误：%+v", step)
	}
	if !step.RejectedAt.Equal(testBase) {
		t.Fatalf("执行前拒绝时间错误：%v", step.RejectedAt)
	}
	if after := len(runEvents(t, h.store, "run-1")); after != before+1 {
		t.Fatalf("应追加一条拒绝事件：%d -> %d", before, after)
	}
	if err := h.svc.RejectBeforeExecution(context.Background(), "run-1", approved.StepID); err != nil {
		t.Fatalf("已拒绝步骤重复执行前拒绝不应报错：%v", err)
	}
	if len(runEvents(t, h.store, "run-1")) != before+1 {
		t.Fatal("已拒绝步骤不应追加事件")
	}
	if err := h.svc.RejectBeforeExecution(context.Background(), "run-1", proposed.StepID); err != nil {
		t.Fatalf("待审步骤执行前拒绝应无操作：%v", err)
	}
	if got := loadRun(t, h, "run-1").Steps[proposed.StepID].Status; got != domain.StepStatusProposed {
		t.Fatalf("待审步骤不应被执行前拒绝修改：%s", got)
	}
	if len(runEvents(t, h.store, "run-1")) != before+1 {
		t.Fatal("待审步骤不应追加拒绝事件")
	}
	if err := h.svc.RejectBeforeExecution(context.Background(), "missing", approved.StepID); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("运行不存在应返回 ErrRunNotFound：%v", err)
	}
	if err := h.svc.RejectBeforeExecution(context.Background(), "run-1", "step-404"); !errors.Is(err, ErrStepNotFound) {
		t.Fatalf("步骤不存在应返回 ErrStepNotFound：%v", err)
	}
}

func TestStopActiveRunsAndKillSwitchInputs(t *testing.T) {
	t.Run("非法终止原因被拒绝", func(t *testing.T) {
		h := newTestHarness(t, harnessOptions{})
		if _, err := h.svc.StopActiveRuns(context.Background(), domain.StopReasonKillSwitch); !IsValidationError(err) || !strings.Contains(err.Error(), "不支持的终止原因") {
			t.Fatalf("非法终止原因应被拒绝：%v", err)
		}
	})
	t.Run("按运行终止与全局终止", func(t *testing.T) {
		h := newTestHarness(t, harnessOptions{})
		mustCreateRun(t, h, validCreateInput())
		mustCreateRun(t, h, validCreateInput())
		if count, err := h.svc.ActiveRunCount(context.Background()); err != nil || count != 2 {
			t.Fatalf("活跃运行数期望 2，实际 %d err=%v", count, err)
		}
		if _, err := h.svc.TriggerKillSwitch(context.Background(), "missing"); !errors.Is(err, ErrRunNotFound) {
			t.Fatalf("未知运行 Kill switch 应返回 ErrRunNotFound：%v", err)
		}
		stopped, err := h.svc.TriggerKillSwitch(context.Background(), "run-1")
		if err != nil || stopped != 1 {
			t.Fatalf("单运行 Kill switch 失败：stopped=%d err=%v", stopped, err)
		}
		if stoppedAgain, err := h.svc.TriggerKillSwitch(context.Background(), "run-1"); err != nil || stoppedAgain != 0 {
			t.Fatalf("重复终止已停止运行应返回 0：stopped=%d err=%v", stoppedAgain, err)
		}
		if countType(runEvents(t, h.store, "run-1"), domain.EventRunStopped) != 1 {
			t.Fatal("单运行终止事件只应追加一次")
		}
		run1 := loadRun(t, h, "run-1")
		run2 := loadRun(t, h, "run-2")
		if !run1.Stopped || run1.StopReason != domain.StopReasonKillSwitch || !run1.StoppedAt.Equal(testBase) {
			t.Fatalf("run-1 应被终止：%+v", run1)
		}
		if run2.Stopped {
			t.Fatalf("单运行终止不应影响其他运行：%+v", run2)
		}
		if h.svc.KillSwitchActive() {
			t.Fatal("单运行终止不应触发全局 Kill switch")
		}
		if _, err := h.svc.ProposeStep(context.Background(), validProposal("run-1")); !errors.Is(err, ErrRunStopped) {
			t.Fatalf("已终止运行不应接受提案：%v", err)
		}
		if _, err := h.svc.ProposeStep(context.Background(), validProposal("run-2")); err != nil {
			t.Fatalf("活跃运行应继续接受提案：%v", err)
		}
		if count, err := h.svc.ActiveRunCount(context.Background()); err != nil || count != 1 {
			t.Fatalf("活跃运行数期望 1，实际 %d err=%v", count, err)
		}
		globalStopped, err := h.svc.TriggerKillSwitch(context.Background(), "")
		if err != nil || globalStopped != 1 {
			t.Fatalf("全局 Kill switch 失败：stopped=%d err=%v", globalStopped, err)
		}
		if !h.svc.KillSwitchActive() {
			t.Fatal("全局 Kill switch 应处于激活状态")
		}
		run2 = loadRun(t, h, "run-2")
		if !run2.Stopped || run2.StopReason != domain.StopReasonKillSwitch {
			t.Fatalf("全局 Kill switch 应停止 run-2：%+v", run2)
		}
		if !errors.Is(h.svc.RunContext("run-2").Err(), context.Canceled) {
			t.Fatal("全局 Kill switch 应取消运行上下文")
		}
		if _, err := h.svc.CreateRun(context.Background(), validCreateInput()); !errors.Is(err, ErrKillSwitchActive) {
			t.Fatalf("全局 Kill switch 后不应创建新运行：%v", err)
		}
		if count, err := h.svc.ActiveRunCount(context.Background()); err != nil || count != 0 {
			t.Fatalf("全局终止后活跃运行数应为 0，实际 %d err=%v", count, err)
		}
		if again, err := h.svc.TriggerKillSwitch(context.Background(), ""); err != nil || again != 0 {
			t.Fatalf("重复全局 Kill switch 应返回 0：stopped=%d err=%v", again, err)
		}
	})
	t.Run("停机终止全部活跃运行", func(t *testing.T) {
		h := newTestHarness(t, harnessOptions{})
		mustCreateRun(t, h, validCreateInput())
		mustCreateRun(t, h, validCreateInput())
		stopped, err := h.svc.StopActiveRuns(context.Background(), domain.StopReasonManual)
		if err != nil || stopped != 2 {
			t.Fatalf("手动终止失败：stopped=%d err=%v", stopped, err)
		}
		again, err := h.svc.StopActiveRuns(context.Background(), domain.StopReasonShutdown)
		if err != nil || again != 0 {
			t.Fatalf("重复终止应返回 0：stopped=%d err=%v", again, err)
		}
		for _, runID := range []string{"run-1", "run-2"} {
			run := loadRun(t, h, runID)
			if !run.Stopped || run.StopReason != domain.StopReasonManual {
				t.Fatalf("%s 终止原因错误：%+v", runID, run)
			}
		}
		if h.svc.KillSwitchActive() {
			t.Fatal("手动终止不应激活全局 Kill switch")
		}
		if _, err := h.svc.CreateRun(context.Background(), validCreateInput()); err != nil {
			t.Fatalf("非全局终止后仍可创建运行：%v", err)
		}
	})
}

// TestServiceToolboxEventFlow 验证工具链三个台账事件的写入与聚合。
func TestServiceToolboxEventFlow(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	runID := "run-1"

	err := h.svc.InventoriedToolbox(context.Background(), InventoriedToolboxInput{
		RunID:         runID,
		Tools:         []domain.ToolboxTool{{Name: "nmap", Path: "/usr/local/bin/nmap", Version: "Nmap 7.95"}, {Name: "rustscan", Path: "/opt/homebrew/bin/rustscan"}},
		Missing:       []string{"naabu", "tlsx"},
		Available:     []string{"port_scan_tcp", "cve_scan"},
		Provisionable: []string{"xss_scan", "dir_brute"},
	})
	if err != nil {
		t.Fatalf("写入盘点事件失败：%v", err)
	}
	err = h.svc.ProvisionedToolbox(context.Background(), ProvisionedToolboxInput{
		RunID: runID, Tool: "dalfox", Method: "go",
		Pkg:    "github.com/hahwul/dalfox/v2@latest",
		Prefix: "data/runs/run-1/toolbin", Path: "data/runs/run-1/toolbin/dalfox",
	})
	if err != nil {
		t.Fatalf("写入安装事件失败：%v", err)
	}
	err = h.svc.CleanedToolbox(context.Background(), CleanedToolboxInput{RunID: runID, Prefix: "data/runs/run-1/toolbin"})
	if err != nil {
		t.Fatalf("写入清理事件失败：%v", err)
	}
	// 重复清理应幂等忽略
	err = h.svc.CleanedToolbox(context.Background(), CleanedToolboxInput{RunID: runID, Prefix: "data/runs/run-1/toolbin"})
	if err != nil {
		t.Fatalf("重复清理应忽略：%v", err)
	}

	run, err := h.svc.LoadRun(context.Background(), runID)
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	if run.Toolbox == nil {
		t.Fatal("运行聚合缺少工具链台账")
	}
	if len(run.Toolbox.Tools) != 2 || run.Toolbox.Tools[0].Name != "nmap" {
		t.Fatalf("盘点快照异常：%+v", run.Toolbox.Tools)
	}
	if len(run.Toolbox.Missing) != 2 || run.Toolbox.Missing[0] != "naabu" {
		t.Fatalf("缺失列表异常：%+v", run.Toolbox.Missing)
	}
	if len(run.Toolbox.Provisions) != 1 || run.Toolbox.Provisions[0].Tool != "dalfox" {
		t.Fatalf("安装台账异常：%+v", run.Toolbox.Provisions)
	}
	if !run.Toolbox.Cleaned || run.Toolbox.CleanedAt.IsZero() {
		t.Fatalf("清理台账异常：%+v", run.Toolbox)
	}

	// 停止的运行拒绝新盘点
	if _, err := h.svc.TriggerKillSwitch(context.Background(), runID); err != nil {
		t.Fatalf("触发终止失败：%v", err)
	}
	err = h.svc.InventoriedToolbox(context.Background(), InventoriedToolboxInput{RunID: runID})
	if err == nil || !strings.Contains(err.Error(), "运行已终止") {
		t.Fatalf("预期已终止运行拒绝盘点，实际 %v", err)
	}
}

// TestServiceCompleteStepRealReceipt 验证真实回执的写入与校验。
func TestServiceCompleteStepRealReceipt(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, validProposal("run-1"))
	if got := mustApprove(t, h, "run-1", step.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("步骤未获批准：%+v", got)
	}
	receipt := domain.Receipt{
		Status:          "ok",
		ElapsedMS:       345,
		Simulated:       false,
		Tool:            "rustscan",
		Capability:      "port_scan_tcp",
		ExitCode:        0,
		ArtifactPath:    "data/artifacts/run-1/step-1.out",
		OutputHash:      strings.Repeat("ab", 32),
		OutputBytes:     1234,
		Provisioned:     true,
		ProvisionMethod: "brew",
	}
	if err := h.svc.CompleteStep(context.Background(), CompleteStepInput{RunID: "run-1", StepID: step.StepID, Receipt: receipt}); err != nil {
		t.Fatalf("写入真实回执失败：%v", err)
	}
	run, err := h.svc.LoadRun(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	got := run.Steps[step.StepID].Receipt
	if got == nil || got.Tool != "rustscan" || got.Simulated || got.OutputHash != strings.Repeat("ab", 32) {
		t.Fatalf("真实回执未完整保存：%+v", got)
	}
}

// TestServiceExecutionEvents 验证执行开始与输出分块事件的写入、校验与限流。
func TestServiceExecutionEvents(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, validProposal("run-1"))
	if got := mustApprove(t, h, "run-1", step.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("步骤未获批准：%+v", got)
	}
	// 输出分块必须先于执行开始 → 报错
	err := h.svc.AppendStepOutput(context.Background(), AppendOutputInput{RunID: "run-1", StepID: step.StepID, Seq: 0, Chunk: "早产输出"})
	if err == nil || !strings.Contains(err.Error(), "尚未开始执行") {
		t.Fatalf("预期「尚未开始执行」错误，实际 %v", err)
	}
	begin := BeginExecutionInput{
		RunID: "run-1", StepID: step.StepID, Tool: "rustscan", Capability: "port_scan_tcp",
		Target: "example.com", Argv: []string{"-a", "example.com", "--ulimit", "5000"},
	}
	if err := h.svc.BeginExecution(context.Background(), begin); err != nil {
		t.Fatalf("写入执行开始事件失败：%v", err)
	}
	// 重复开始 → 聚合报错
	if err := h.svc.BeginExecution(context.Background(), begin); err == nil || !strings.Contains(err.Error(), "重复开始执行") {
		t.Fatalf("预期重复开始执行错误，实际 %v", err)
	}
	if err := h.svc.AppendStepOutput(context.Background(), AppendOutputInput{RunID: "run-1", StepID: step.StepID, Seq: 0, Chunk: "Open 10.0.0.1:80"}); err != nil {
		t.Fatalf("写入输出分块失败：%v", err)
	}
	// 超限分块：写入 maxOutputChunksPerStep 条后静默忽略
	for seq := 1; seq <= maxOutputChunksPerStep+5; seq++ {
		if err := h.svc.AppendStepOutput(context.Background(), AppendOutputInput{RunID: "run-1", StepID: step.StepID, Seq: seq, Chunk: "x"}); err != nil {
			t.Fatalf("第 %d 条分块写入失败：%v", seq, err)
		}
	}
	run, err := h.svc.LoadRun(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	got := run.Steps[step.StepID]
	if got.Executing == nil || got.Executing.Tool != "rustscan" || len(got.Executing.Argv) != 4 {
		t.Fatalf("执行信息异常：%+v", got.Executing)
	}
	if len(got.Executing.OutputChunks) != maxOutputChunksPerStep {
		t.Fatalf("预期输出分块被限制在 %d 条，实际 %d", maxOutputChunksPerStep, len(got.Executing.OutputChunks))
	}
	// 停止运行后输出分块静默忽略
	if _, err := h.svc.TriggerKillSwitch(context.Background(), "run-1"); err != nil {
		t.Fatalf("触发终止失败：%v", err)
	}
	if err := h.svc.AppendStepOutput(context.Background(), AppendOutputInput{RunID: "run-1", StepID: step.StepID, Seq: 999, Chunk: "停止后"}); err != nil {
		t.Fatalf("停止后写入输出分块应静默忽略：%v", err)
	}
}

// TestServiceBeginExecutionValidationTable 验证执行开始事件的校验表。
func TestServiceBeginExecutionValidationTable(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, validProposal("run-1"))
	mustApprove(t, h, "run-1", step.StepID)
	base := func() BeginExecutionInput {
		return BeginExecutionInput{RunID: "run-1", StepID: step.StepID, Tool: "nmap", Capability: "port_scan_tcp", Target: "example.com", Argv: []string{"-sS"}}
	}
	cases := []struct {
		name        string
		mutate      func(input *BeginExecutionInput)
		errContains string
	}{
		{name: "空运行标识", mutate: func(input *BeginExecutionInput) { input.RunID = " " }, errContains: "运行标识和步骤标识不能为空"},
		{name: "空工具名", mutate: func(input *BeginExecutionInput) { input.Tool = "" }, errContains: "工具名长度必须在 1 到 64 个字符之间"},
		{name: "参数过多", mutate: func(input *BeginExecutionInput) { input.Argv = make([]string, 33) }, errContains: "参数摘要不能超过 32 项"},
		{name: "步骤不存在", mutate: func(input *BeginExecutionInput) { input.StepID = "step-404" }, errContains: "步骤不存在"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := base()
			tc.mutate(&input)
			err := h.svc.BeginExecution(context.Background(), input)
			if err == nil || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("预期错误包含 %q，实际 %v", tc.errContains, err)
			}
		})
	}
}

// TestServiceKillSwitchPersistsAcrossRestart 验证全局 Kill switch 事件溯源持久化：
// 用同一事件存储重建服务后，Kill switch 仍然生效（fail-closed）。
func TestServiceKillSwitchPersistsAcrossRestart(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	if h.svc.KillSwitchActive() {
		t.Fatal("初始状态不应触发 Kill switch")
	}
	if _, err := h.svc.TriggerKillSwitch(context.Background(), ""); err != nil {
		t.Fatalf("触发全局 Kill switch 失败：%v", err)
	}
	if !h.svc.KillSwitchActive() {
		t.Fatal("触发后 Kill switch 应生效")
	}
	// 用同一事件存储重建服务（模拟服务重启）
	rebuilt := NewService(ServiceOptions{
		Store:                    h.store,
		Bus:                      bus.New(),
		Now:                      func() time.Time { return testBase.Add(2 * time.Hour) },
		NewID:                    h.ids.Next,
		DefaultMaxSteps:          30,
		DefaultMaxStepsPerMinute: 5,
	})
	if !rebuilt.KillSwitchActive() {
		t.Fatal("重启后全局 Kill switch 应保持生效（事件溯源持久化）")
	}
	// 重启后仍拒绝创建新运行
	if _, err := rebuilt.CreateRun(context.Background(), validCreateInput()); err == nil || !strings.Contains(err.Error(), "Kill switch 已触发") {
		t.Fatalf("重启后应拒绝创建新运行，实际 %v", err)
	}
}

// TestServiceRejectOrphanApprovedSteps 验证崩溃重启恢复：已批准未完成的步骤被作废，
// 已停止的运行不受影响。
func TestServiceRejectOrphanApprovedSteps(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	step := mustPropose(t, h, validProposal("run-1"))
	if got := mustApprove(t, h, "run-1", step.StepID); got.Status != domain.StepStatusApproved {
		t.Fatalf("步骤未获批准：%+v", got)
	}
	// 第二个运行已停止，其已批准步骤不应被恢复逻辑触碰
	input2 := validCreateInput()
	input2.EngagementID = "eng-002"
	mustCreateRun(t, h, input2)
	step2 := mustPropose(t, h, ProposeStepInput{RunID: "run-2", Agent: "planner", Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "测试", ExpectedSignals: []string{"x"}})
	mustApprove(t, h, "run-2", step2.StepID)
	if _, err := h.svc.TriggerKillSwitch(context.Background(), "run-2"); err != nil {
		t.Fatalf("停止第二个运行失败：%v", err)
	}
	// 模拟重启：新服务挂同一存储，执行恢复
	rebuilt := NewService(ServiceOptions{
		Store:                    h.store,
		Bus:                      bus.New(),
		Now:                      func() time.Time { return testBase.Add(2 * time.Hour) },
		NewID:                    h.ids.Next,
		DefaultMaxSteps:          30,
		DefaultMaxStepsPerMinute: 5,
	})
	rejected, err := rebuilt.RejectOrphanApprovedSteps(context.Background())
	if err != nil {
		t.Fatalf("恢复失败：%v", err)
	}
	if rejected != 1 {
		t.Fatalf("预期只作废 1 个孤儿步骤（活跃运行），实际 %d", rejected)
	}
	run, err := rebuilt.LoadRun(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	got := run.Steps[step.StepID]
	if got.Status != domain.StepStatusRejected || got.ReasonCode != domain.ReasonEngineRestart {
		t.Fatalf("孤儿步骤应被作废为 engine_restart，实际 %+v", got)
	}
	if !strings.Contains(got.ReasonZh, "服务重启") {
		t.Fatalf("拒绝原因缺少中文说明：%s", got.ReasonZh)
	}
	// 已停止的运行不受影响
	run2, err := rebuilt.LoadRun(context.Background(), "run-2")
	if err != nil {
		t.Fatalf("读取运行 2 失败：%v", err)
	}
	if run2.Steps[step2.StepID].Status != domain.StepStatusApproved {
		t.Fatalf("已停止运行的步骤不应被恢复逻辑触碰：%+v", run2.Steps[step2.StepID])
	}
	// 重复执行恢复应幂等（无新孤儿）
	if again, err := rebuilt.RejectOrphanApprovedSteps(context.Background()); err != nil || again != 0 {
		t.Fatalf("重复恢复应返回 0，实际 %d %v", again, err)
	}
}

// TestServiceRecordPlannerFailure 验证规划失败事件的写入与已停止运行的静默忽略。
func TestServiceRecordPlannerFailure(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	err := h.svc.RecordPlannerFailure(context.Background(), RecordPlannerFailureInput{RunID: "run-1", ErrorZh: "规划器调用模型失败：connection refused"})
	if err != nil {
		t.Fatalf("写入规划失败事件失败：%v", err)
	}
	run, err := h.svc.LoadRun(context.Background(), "run-1")
	if err != nil {
		t.Fatalf("读取运行失败：%v", err)
	}
	if len(run.PlannerFails) != 1 || run.PlannerFails[0].ErrorZh != "规划器调用模型失败：connection refused" {
		t.Fatalf("规划失败记录异常：%+v", run.PlannerFails)
	}
	// 已停止的运行静默忽略
	if _, err := h.svc.TriggerKillSwitch(context.Background(), "run-1"); err != nil {
		t.Fatalf("终止运行失败：%v", err)
	}
	if err := h.svc.RecordPlannerFailure(context.Background(), RecordPlannerFailureInput{RunID: "run-1", ErrorZh: "再次失败"}); err != nil {
		t.Fatalf("已停止运行应静默忽略：%v", err)
	}
}
