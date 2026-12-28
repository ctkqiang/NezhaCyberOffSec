package app

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/agents/planner"
	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
	"nezha_cyber_offsec/internal/projections"
	"nezha_cyber_offsec/internal/runners"
)

func TestEngineFullPipelineWithTelemetry(t *testing.T) {
	cases := []struct {
		name     string
		newStore func(*testing.T) eventstore.Store
	}{
		{name: "内存事件存储", newStore: func(*testing.T) eventstore.Store { return eventstore.NewMemoryStore() }},
		{name: "SQLite事件存储", newStore: openSQLiteTestStore},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := tc.newStore(t)
			h := newTestHarness(t, harnessOptions{
				store:       store,
				startEngine: true,
				plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
					if call > 0 || input.Retest != nil {
						return nil, nil
					}
					return []planner.Suggestion{
						{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "核验主站 HTTP 基线响应", ExpectedSignals: []string{"状态码", "响应头"}},
						{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "核验接口域名 DNS 解析基线", ExpectedSignals: []string{"解析记录"}},
						{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "核验内网地址 TLS 握手基线", ExpectedSignals: []string{"证书链"}},
					}, nil
				},
			})
			mustCreateRun(t, h, validCreateInput())
			waitFor(t, 10*time.Second, "三个基线步骤完成并完成关联", func() bool {
				run, err := h.svc.LoadRun(context.Background(), "run-1")
				if err != nil {
					return false
				}
				if len(run.StepOrder) != 3 || len(run.Approvals) != 3 {
					return false
				}
				for _, stepID := range run.StepOrder {
					step := run.Steps[stepID]
					if step.Status != domain.StepStatusCompleted || step.Correlation == nil {
						return false
					}
				}
				return len(h.planner.Calls()) == 2 && len(h.executor.Calls()) == 3
			})

			calls := h.planner.Calls()
			if len(calls) != 2 {
				t.Fatalf("规划器调用次数期望 2（首次规划 + 批次结束后的续测规划），实际 %d", len(calls))
			}
			planInput := calls[0]
			if planInput.RunID != "run-1" || planInput.EngagementID != "eng-001" {
				t.Fatalf("规划输入运行标识错误：%+v", planInput)
			}
			if !reflect.DeepEqual(planInput.Allowlist, []string{"example.com", "*.example.org", "10.0.0.0/8"}) {
				t.Fatalf("规划输入允许列表错误：%v", planInput.Allowlist)
			}
			if planInput.WindowStart != "2026-07-01T09:00:00Z" || planInput.WindowEnd != "2026-07-01T12:00:00Z" {
				t.Fatalf("规划输入时间窗错误：%q ~ %q", planInput.WindowStart, planInput.WindowEnd)
			}
			if planInput.MaxSteps != 10 || planInput.ApprovedSteps != 0 || planInput.RemainingSteps != 10 {
				t.Fatalf("规划输入额度字段错误：%+v", planInput)
			}
			if planInput.Retest != nil || len(planInput.Recent) != 0 {
				t.Fatalf("首次规划不应包含复测提示或历史步骤：%+v", planInput)
			}

			run := loadRun(t, h, "run-1")
			if !reflect.DeepEqual(run.StepOrder, []string{"step-1", "step-2", "step-3"}) {
				t.Fatalf("步骤顺序错误：%v", run.StepOrder)
			}
			expectedSteps := []struct {
				stepID  string
				action  string
				target  string
				elapsed int64
				method  string
				path    string
			}{
				{stepID: "step-1", action: domain.ActionHTTPBaseline, target: "example.com", elapsed: 12, method: "GET", path: "/"},
				{stepID: "step-2", action: domain.ActionDNSBaseline, target: "api.example.org", elapsed: 4, method: "DNS", path: "api.example.org"},
				{stepID: "step-3", action: domain.ActionTLSBaseline, target: "10.0.0.5", elapsed: 7, method: "TLS", path: "10.0.0.5"},
			}
			for index, expected := range expectedSteps {
				step := run.Steps[expected.stepID]
				if step == nil {
					t.Fatalf("缺少步骤 %s", expected.stepID)
				}
				if step.Action != expected.action || step.Target != expected.target || step.Status != domain.StepStatusCompleted {
					t.Fatalf("步骤 %s 字段错误：%+v", expected.stepID, step)
				}
				if step.Agent != "planner" || step.RevisesStepID != "" || !step.ProposedAt.Equal(testBase) || !step.ApprovedAt.Equal(testBase) || !step.CompletedAt.Equal(testBase) {
					t.Fatalf("步骤 %s 时间或代理字段错误：%+v", expected.stepID, step)
				}
				if step.Gate.Result != "approved" || step.Gate.ApprovedCount != index+1 || step.Gate.ApprovalsLastMinute != index+1 || step.Gate.MaxSteps != 10 || step.Gate.MaxStepsPerMinute != 5 || !step.Gate.CheckedAt.Equal(testBase) {
					t.Fatalf("步骤 %s 闸门摘要错误：%+v", expected.stepID, step.Gate)
				}
				if step.Receipt == nil || step.Receipt.Status != "ok" || !step.Receipt.Simulated || step.Receipt.ElapsedMS != expected.elapsed {
					t.Fatalf("步骤 %s 回执错误：%+v", expected.stepID, step.Receipt)
				}
				if step.Correlation == nil || step.Correlation.Classification != domain.ClassificationMissed {
					t.Fatalf("步骤 %s 初始关联应为漏检：%+v", expected.stepID, step.Correlation)
				}
				if step.Correlation.AlertIDs == nil || len(step.Correlation.AlertIDs) != 0 {
					t.Fatalf("漏检警报列表应为非 nil 空切片：%#v", step.Correlation.AlertIDs)
				}
				if !step.Correlation.Window.Start.Equal(testBase) || !step.Correlation.Window.End.Equal(testBase.Add(2*time.Minute)) {
					t.Fatalf("步骤 %s 关联窗口错误：%+v", expected.stepID, step.Correlation.Window)
				}
				if !step.Correlation.CorrelatedAt.Equal(testBase) {
					t.Fatalf("步骤 %s 关联时间错误：%v", expected.stepID, step.Correlation.CorrelatedAt)
				}
			}

			execCalls := h.executor.Calls()
			sort.Slice(execCalls, func(i, j int) bool { return execCalls[i].StepID < execCalls[j].StepID })
			if len(execCalls) != len(expectedSteps) {
				t.Fatalf("执行器调用次数期望 %d，实际 %d", len(expectedSteps), len(execCalls))
			}
			for index, expected := range expectedSteps {
				call := execCalls[index]
				if call.RunID != "run-1" || call.StepID != expected.stepID || call.Action != expected.action || call.Target != expected.target {
					t.Fatalf("执行器调用字段错误：%+v", call)
				}
				if call.Method != expected.method || call.Path != expected.path || call.Body != nil {
					t.Fatalf("执行器推导请求错误：%+v", call)
				}
			}

			httpStep := findStepByAction(run, domain.ActionHTTPBaseline)
			dnsStep := findStepByAction(run, domain.ActionDNSBaseline)
			tlsStep := findStepByAction(run, domain.ActionTLSBaseline)
			if httpStep == nil || dnsStep == nil || tlsStep == nil {
				t.Fatal("缺少预期基线步骤")
			}

			httpResult, err := h.svc.ImportTelemetry(context.Background(), ImportTelemetryInput{
				RunID:      "run-1",
				AlertID:    "alert-http-1",
				StepID:     httpStep.StepID,
				ObservedAt: testBase.Add(30 * time.Second),
				Source:     "siem",
				Rule:       "rule-http-baseline",
				Message:    "HTTP 基线命中告警",
			})
			if err != nil || httpResult.Duplicate {
				t.Fatalf("导入 HTTP 警报失败：%+v %v", httpResult, err)
			}
			waitFor(t, 5*time.Second, "HTTP 步骤关联为已检出", func() bool {
				current, err := h.svc.LoadRun(context.Background(), "run-1")
				if err != nil {
					return false
				}
				step := current.Steps[httpStep.StepID]
				corr := step.Correlation
				return corr != nil && corr.Classification == domain.ClassificationDetected && len(corr.AlertIDs) == 1 && corr.AlertIDs[0] == "alert-http-1"
			})

			for _, alert := range []ImportTelemetryInput{
				{
					RunID:      "run-1",
					AlertID:    "alert-dns-b",
					StepID:     dnsStep.StepID,
					ObservedAt: testBase,
					Source:     "ndr",
					Rule:       "rule-dns-baseline",
					Message:    "闭区间起点命中告警",
				},
				{
					RunID:      "run-1",
					AlertID:    "alert-dns-a",
					StepID:     dnsStep.StepID,
					ObservedAt: testBase.Add(2 * time.Minute),
					Source:     "ndr",
					Rule:       "rule-dns-baseline",
					Message:    "闭区间终点命中告警",
				},
				{
					RunID:      "run-1",
					AlertID:    "bg-1",
					ObservedAt: testBase.Add(10 * time.Second),
					Source:     "edr",
					Rule:       "rule-background",
					Message:    "无步骤归属的背景警报",
				},
			} {
				result, err := h.svc.ImportTelemetry(context.Background(), alert)
				if err != nil || result.Duplicate {
					t.Fatalf("导入遥测失败（%s）：%+v %v", alert.AlertID, result, err)
				}
			}

			waitFor(t, 5*time.Second, "遥测关联与投影达到最终状态", func() bool {
				current, err := h.svc.LoadRun(context.Background(), "run-1")
				if err != nil {
					return false
				}
				dnsCorr := current.Steps[dnsStep.StepID].Correlation
				if dnsCorr == nil || dnsCorr.Classification != domain.ClassificationNoisy {
					return false
				}
				coverage := h.engine.Projections().Coverage("run-1")
				if len(coverage.Runs) != 1 {
					return false
				}
				row := coverage.Runs[0]
				if row.Detected != 1 || row.Missed != 1 || row.Noisy != 1 || row.Total != 3 || row.BackgroundAlerts != 1 {
					return false
				}
				if len(h.engine.Projections().Findings("run-1").Findings) != 2 {
					return false
				}
				return len(h.engine.Projections().Timeline("run-1").Events) == len(runEvents(t, h.store, "run-1"))
			})

			run = loadRun(t, h, "run-1")
			httpCorr := run.Steps[httpStep.StepID].Correlation
			if httpCorr.Classification != domain.ClassificationDetected || !reflect.DeepEqual(httpCorr.AlertIDs, []string{"alert-http-1"}) {
				t.Fatalf("HTTP 步骤关联结果错误：%+v", httpCorr)
			}
			if !httpCorr.CorrelatedAt.Equal(testBase) {
				t.Fatalf("HTTP 步骤关联时间错误：%v", httpCorr.CorrelatedAt)
			}
			dnsCorr := run.Steps[dnsStep.StepID].Correlation
			if dnsCorr.Classification != domain.ClassificationNoisy || !reflect.DeepEqual(dnsCorr.AlertIDs, []string{"alert-dns-a", "alert-dns-b"}) {
				t.Fatalf("DNS 步骤关联结果错误：%+v", dnsCorr)
			}
			if !dnsCorr.Window.Start.Equal(testBase) || !dnsCorr.Window.End.Equal(testBase.Add(2*time.Minute)) {
				t.Fatalf("DNS 步骤关联窗口错误：%+v", dnsCorr.Window)
			}
			tlsCorr := run.Steps[tlsStep.StepID].Correlation
			if tlsCorr.Classification != domain.ClassificationMissed || len(tlsCorr.AlertIDs) != 0 {
				t.Fatalf("TLS 步骤关联结果错误：%+v", tlsCorr)
			}
			if len(run.Alerts) != 4 || len(run.AlertOrder) != 4 {
				t.Fatalf("运行警报集合错误：%d/%d", len(run.Alerts), len(run.AlertOrder))
			}
			background := run.Alerts["bg-1"]
			if background.StepID != "" || !background.ObservedAt.Equal(testBase.Add(10*time.Second)) || background.ObservedAt.Location() != time.UTC {
				t.Fatalf("背景警报字段错误：%+v", background)
			}

			duplicate, err := h.svc.ImportTelemetry(context.Background(), ImportTelemetryInput{
				RunID:      "run-1",
				AlertID:    "alert-http-1",
				StepID:     httpStep.StepID,
				ObservedAt: testBase.Add(time.Hour),
				Source:     "siem",
				Rule:       "rule-http-baseline",
				Message:    "重复上报",
			})
			if err != nil || !duplicate.Duplicate {
				t.Fatalf("重复导入应标记重复：%+v %v", duplicate, err)
			}

			events := runEvents(t, h.store, "run-1")
			if len(events) != 19 && len(events) != 20 {
				t.Fatalf("运行事件总数期望 19 或 20，实际 %d：%v", len(events), eventTypes(events))
			}
			if events[0].Type != domain.EventRunCreated || events[0].Version != 1 {
				t.Fatalf("运行流首条事件错误：%+v", events[0])
			}
			for index, ev := range events {
				if ev.Version != int64(index+1) {
					t.Fatalf("事件版本不连续：第 %d 条版本 %d", index, ev.Version)
				}
				if ev.StreamID != "run:run-1" || ev.ID == "" || ev.RecordedAt.IsZero() {
					t.Fatalf("事件元数据错误：%+v", ev)
				}
				if ev.Type == domain.EventRunStopped || ev.Type == domain.EventStepRejected {
					t.Fatalf("正常全链路不应出现终止或拒绝事件：%s", ev.Type)
				}
			}
			typeCounts := make(map[string]int)
			for _, ev := range events {
				typeCounts[ev.Type]++
			}
			correlatedCount := typeCounts[domain.EventTelemetryCorrelated]
			if correlatedCount < 5 || correlatedCount > 6 {
				t.Fatalf("关联事件数量应在 5 到 6 条之间，实际 %d：%v", correlatedCount, eventTypes(events))
			}
			typeCounts[domain.EventTelemetryCorrelated] = 5
			expectedCounts := map[string]int{
				domain.EventRunCreated:          1,
				domain.EventStepProposed:        3,
				domain.EventStepApproved:        3,
				domain.EventStepCompleted:       3,
				domain.EventTelemetryImported:   4,
				domain.EventTelemetryCorrelated: 5,
			}
			if !reflect.DeepEqual(typeCounts, expectedCounts) {
				t.Fatalf("事件类型计数错误：期望 %v，实际 %v", expectedCounts, typeCounts)
			}
			all := allEvents(t, h.store)
			if len(all) != len(events)+1 {
				t.Fatalf("全局事件总数期望 %d，实际 %d", len(events)+1, len(all))
			}
			ids := make(map[string]struct{}, len(all))
			engagementCount := 0
			for _, ev := range all {
				if ev.ID == "" {
					t.Fatal("存在缺少唯一标识的事件")
				}
				if _, exists := ids[ev.ID]; exists {
					t.Fatalf("事件唯一标识重复：%s", ev.ID)
				}
				ids[ev.ID] = struct{}{}
				if ev.StreamID == "engagement:eng-001" {
					engagementCount++
					if ev.Type != domain.EventEngagementScopeVerified || ev.Version != 1 {
						t.Fatalf("授权事件流错误：%+v", ev)
					}
				}
			}
			if engagementCount != 1 {
				t.Fatalf("授权事件流数量期望 1，实际 %d", engagementCount)
			}

			engineProjections := h.engine.Projections()
			findingsView := engineProjections.Findings("run-1")
			if len(findingsView.Findings) != 2 {
				t.Fatalf("缺口视图期望 2 条，实际 %d", len(findingsView.Findings))
			}
			dnsFinding := findingsView.Findings[0]
			if dnsFinding.StepID != dnsStep.StepID || dnsFinding.Classification != domain.ClassificationNoisy || dnsFinding.Action != domain.ActionDNSBaseline || dnsFinding.Target != "api.example.org" || dnsFinding.Rationale != "核验接口域名 DNS 解析基线" {
				t.Fatalf("DNS 发现字段错误：%+v", dnsFinding)
			}
			if !reflect.DeepEqual(dnsFinding.AlertIDs, []string{"alert-dns-a", "alert-dns-b"}) || dnsFinding.NoteZh != "命中多条关联警报（告警噪声）" || dnsFinding.RunID != "run-1" {
				t.Fatalf("DNS 发现警报或说明错误：%+v", dnsFinding)
			}
			if !dnsFinding.Window.Start.Equal(testBase) || !dnsFinding.Window.End.Equal(testBase.Add(2*time.Minute)) || !dnsFinding.CorrelatedAt.Equal(testBase) {
				t.Fatalf("DNS 发现时间字段错误：%+v", dnsFinding)
			}
			tlsFinding := findingsView.Findings[1]
			if tlsFinding.StepID != tlsStep.StepID || tlsFinding.Classification != domain.ClassificationMissed || tlsFinding.Action != domain.ActionTLSBaseline || tlsFinding.Target != "10.0.0.5" {
				t.Fatalf("TLS 发现字段错误：%+v", tlsFinding)
			}
			if tlsFinding.AlertIDs == nil || len(tlsFinding.AlertIDs) != 0 || tlsFinding.NoteZh != "未检测到关联警报（检测缺口）" {
				t.Fatalf("TLS 发现警报或说明错误：%+v", tlsFinding)
			}

			runCoverage := engineProjections.Coverage("run-1")
			if len(runCoverage.Runs) != 1 {
				t.Fatalf("单运行覆盖行数期望 1，实际 %d", len(runCoverage.Runs))
			}
			expectedRow := projections.RunCoverage{RunID: "run-1", Detected: 1, Missed: 1, Noisy: 1, Total: 3, BackgroundAlerts: 1}
			if runCoverage.Runs[0] != expectedRow {
				t.Fatalf("单运行覆盖错误：期望 %+v，实际 %+v", expectedRow, runCoverage.Runs[0])
			}
			expectedOverall := projections.CoverageCounts{Detected: 1, Missed: 1, Noisy: 1, Total: 3, BackgroundAlerts: 1}
			allCoverage := engineProjections.Coverage("")
			if allCoverage.Overall != expectedOverall || len(allCoverage.Runs) != 1 || allCoverage.Runs[0] != expectedRow {
				t.Fatalf("全局覆盖错误：%+v", allCoverage)
			}

			replayed := projections.NewRegistry()
			for _, ev := range all {
				if err := replayed.Apply(ev); err != nil {
					t.Fatalf("重放事件失败（%s）：%v", ev.Type, err)
				}
			}
			if !reflect.DeepEqual(replayed.Timeline("run-1"), engineProjections.Timeline("run-1")) {
				t.Fatal("离线重放时间线与在线投影不一致")
			}
			if !reflect.DeepEqual(replayed.Timeline(""), engineProjections.Timeline("")) {
				t.Fatal("离线重放全局时间线与在线投影不一致")
			}
			if !reflect.DeepEqual(replayed.Findings("run-1"), engineProjections.Findings("run-1")) {
				t.Fatal("离线重放发现视图与在线投影不一致")
			}
			if !reflect.DeepEqual(replayed.Findings(""), engineProjections.Findings("")) {
				t.Fatal("离线重放全局发现视图与在线投影不一致")
			}
			if !reflect.DeepEqual(replayed.Coverage("run-1"), engineProjections.Coverage("run-1")) {
				t.Fatal("离线重放单运行覆盖与在线投影不一致")
			}
			if !reflect.DeepEqual(replayed.Coverage(""), engineProjections.Coverage("")) {
				t.Fatal("离线重放全局覆盖与在线投影不一致")
			}
			if len(replayed.Timeline("run-1").Events) != len(events) {
				t.Fatalf("在线时间线事件数期望 %d，实际 %d", len(events), len(replayed.Timeline("run-1").Events))
			}
		})
	}
}

func TestEngineGateRejectionTable(t *testing.T) {
	cases := []struct {
		name        string
		target      string
		mutateInput func(input *CreateRunInput)
		wantReason  string
		wantRetest  bool
	}{
		{name: "目标越界", target: "outside.example.net", wantReason: domain.ReasonTargetNotAllowed, wantRetest: true},
		{
			name:        "所有权未验证",
			target:      "example.com",
			mutateInput: func(input *CreateRunInput) { input.OwnershipVerified = false },
			wantReason:  domain.ReasonOwnershipUnverified,
			wantRetest:  true,
		},
		{
			name:   "时间窗已过期",
			target: "example.com",
			mutateInput: func(input *CreateRunInput) {
				input.WindowStart = testBase.Add(-3 * time.Hour)
				input.WindowEnd = testBase.Add(-time.Hour)
			},
			wantReason: domain.ReasonOutsideTimeWindow,
			wantRetest: false,
		},
		{
			name:   "时间窗尚未开始",
			target: "example.com",
			mutateInput: func(input *CreateRunInput) {
				input.WindowStart = testBase.Add(time.Hour)
				input.WindowEnd = testBase.Add(2 * time.Hour)
			},
			wantReason: domain.ReasonOutsideTimeWindow,
			wantRetest: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			h := newTestHarness(t, harnessOptions{
				startEngine: true,
				plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
					if call > 0 || input.Retest != nil {
						return nil, nil
					}
					return []planner.Suggestion{
						{Action: domain.ActionHTTPBaseline, Target: target, Rationale: "核验边界目标基线响应", ExpectedSignals: []string{"状态码"}},
					}, nil
				},
			})
			input := validCreateInput()
			if tc.mutateInput != nil {
				tc.mutateInput(&input)
			}
			mustCreateRun(t, h, input)
			wantCalls := 1
			if tc.wantRetest {
				wantCalls = 2
			}
			waitFor(t, 5*time.Second, "步骤被闸门拒绝且完成后续复测规划检查", func() bool {
				run, err := h.svc.LoadRun(context.Background(), "run-1")
				if err != nil {
					return false
				}
				step := run.Steps["step-1"]
				return step != nil && step.Status == domain.StepStatusRejected && len(h.planner.Calls()) == wantCalls
			})
			time.Sleep(40 * time.Millisecond)
			run := loadRun(t, h, "run-1")
			if len(run.StepOrder) != 1 {
				t.Fatalf("拒绝后不应继续产生新步骤：%v", run.StepOrder)
			}
			step := run.Steps["step-1"]
			if step.Status != domain.StepStatusRejected || step.ReasonCode != tc.wantReason {
				t.Fatalf("拒绝原因期望 %q，实际 %s（%s）", tc.wantReason, step.ReasonCode, step.ReasonZh)
			}
			if !containsChinese(step.ReasonZh) || !step.RejectedAt.Equal(testBase) || !step.ApprovedAt.IsZero() || step.Gate != (domain.GateSummary{}) {
				t.Fatalf("拒绝步骤字段错误：%+v", step)
			}
			if run.Stopped || h.svc.RunContext("run-1").Err() != nil {
				t.Fatal("策略拒绝只应停止当前步骤，不应终止运行")
			}
			if len(h.executor.Calls()) != 0 {
				t.Fatalf("被拒绝步骤不应触发执行：%d", len(h.executor.Calls()))
			}
			events := runEvents(t, h.store, "run-1")
			if got := eventTypes(events); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventStepProposed, domain.EventStepRejected}) {
				t.Fatalf("拒绝路径事件序列错误：%v", got)
			}

			calls := h.planner.Calls()
			if tc.wantRetest {
				if len(calls) != 2 {
					t.Fatalf("规划器调用次数期望 2，实际 %d", len(calls))
				}
			} else if len(calls) != 1 {
				t.Fatalf("时间窗类拒绝不应触发复测，规划器调用次数期望 1，实际 %d", len(calls))
			}
			if calls[0].Retest != nil || len(calls[0].Recent) != 0 {
				t.Fatalf("首次规划输入错误：%+v", calls[0])
			}
			if !tc.wantRetest {
				return
			}
			second := calls[1]
			if second.Retest == nil {
				t.Fatal("拒绝后规划输入应携带复测提示")
			}
			hint := second.Retest
			if hint.StepID != "step-1" || hint.Action != domain.ActionHTTPBaseline || hint.Target != target || hint.ReasonCode != tc.wantReason || hint.ReasonZh != step.ReasonZh || hint.ReceiptStatus != "" {
				t.Fatalf("复测提示字段错误：%+v", hint)
			}
			if len(second.Recent) != 1 {
				t.Fatalf("规划输入最近步骤期望 1 条，实际 %d", len(second.Recent))
			}
			recent := second.Recent[0]
			if recent.StepID != "step-1" || recent.Action != domain.ActionHTTPBaseline || recent.Target != target || recent.Outcome != domain.StepStatusRejected || recent.ReasonCode != tc.wantReason || recent.ReasonZh != step.ReasonZh || recent.ReceiptStatus != "" {
				t.Fatalf("最近步骤字段错误：%+v", recent)
			}
			if second.ApprovedSteps != 0 || second.RemainingSteps != 10 {
				t.Fatalf("复测规划额度字段错误：%+v", second)
			}

			registry := h.engine.Projections()
			findings := registry.Findings("run-1")
			if findings.Findings == nil || len(findings.Findings) != 0 {
				t.Fatalf("被拒绝步骤不应产生发现：%+v", findings)
			}
			coverage := registry.Coverage("run-1")
			if len(coverage.Runs) != 1 || coverage.Runs[0] != (projections.RunCoverage{RunID: "run-1"}) {
				t.Fatalf("被拒绝步骤不应计入覆盖统计：%+v", coverage)
			}
			if len(registry.Timeline("run-1").Events) != 3 {
				t.Fatalf("时间线事件数期望 3，实际 %d", len(registry.Timeline("run-1").Events))
			}
		})
	}
}

func TestEngineQuotaExhaustedTerminatesRun(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			if call > 0 || input.Retest != nil {
				return nil, nil
			}
			return []planner.Suggestion{
				{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "核验主站 HTTP 基线响应", ExpectedSignals: []string{"状态码"}},
				{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "核验接口域名 DNS 解析基线", ExpectedSignals: []string{"解析记录"}},
				{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "核验内网地址 TLS 握手基线", ExpectedSignals: []string{"证书链"}},
			}, nil
		},
	})
	input := validCreateInput()
	input.MaxSteps = 1
	input.MaxStepsPerMinute = 5
	mustCreateRun(t, h, input)
	waitFor(t, 5*time.Second, "额度耗尽终止运行并停止提案", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || !run.Stopped || run.StopReason != domain.StopReasonBudgetExhausted {
			return false
		}
		if len(run.StepOrder) < 2 || len(h.planner.Calls()) != 1 {
			return false
		}
		for _, stepID := range run.StepOrder {
			if run.Steps[stepID].Status == domain.StepStatusProposed {
				return false
			}
		}
		return true
	})
	time.Sleep(60 * time.Millisecond)
	run := loadRun(t, h, "run-1")
	if !run.Stopped || run.StopReason != domain.StopReasonBudgetExhausted || !run.StoppedAt.Equal(testBase) {
		t.Fatalf("额度耗尽未正确终止运行：%+v", run)
	}
	if !errors.Is(h.svc.RunContext("run-1").Err(), context.Canceled) {
		t.Fatal("额度耗尽应取消运行上下文")
	}
	if len(h.planner.Calls()) != 1 {
		t.Fatalf("终止后不应继续规划：规划器调用 %d 次", len(h.planner.Calls()))
	}
	if len(run.StepOrder) < 2 || len(run.StepOrder) > 3 {
		t.Fatalf("步骤数量错误：%v", run.StepOrder)
	}
	approvedCount := 0
	rejectedCount := 0
	for _, stepID := range run.StepOrder {
		step := run.Steps[stepID]
		switch step.Status {
		case domain.StepStatusApproved, domain.StepStatusCompleted:
			approvedCount++
			if step.ApprovedAt.IsZero() || step.ReasonCode != "" {
				t.Fatalf("获批步骤字段错误：%+v", step)
			}
		case domain.StepStatusRejected:
			rejectedCount++
			if step.ReasonCode != domain.ReasonQuotaExhausted || !containsChinese(step.ReasonZh) || !strings.Contains(step.ReasonZh, "额度") || !step.ApprovedAt.IsZero() {
				t.Fatalf("额度拒绝步骤字段错误：%+v", step)
			}
		default:
			t.Fatalf("终止后不应存在待审步骤：%+v", step)
		}
	}
	if approvedCount != 1 || rejectedCount < 1 {
		t.Fatalf("获批与拒绝步骤计数错误：approved=%d rejected=%d", approvedCount, rejectedCount)
	}
	events := runEvents(t, h.store, "run-1")
	if countType(events, domain.EventRunStopped) != 1 {
		t.Fatalf("终止事件应恰好一条：%v", eventTypes(events))
	}
	if countType(events, domain.EventStepApproved) != 1 {
		t.Fatalf("批准事件应恰好一条：%v", eventTypes(events))
	}
	for index, ev := range events {
		if ev.Version != int64(index+1) {
			t.Fatalf("事件版本不连续：第 %d 条版本 %d", index, ev.Version)
		}
	}
	if _, err := h.svc.ProposeStep(context.Background(), validProposal("run-1")); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("已终止运行不应接受新提案：%v", err)
	}
	secondRun, err := h.svc.CreateRun(context.Background(), validCreateInput())
	if err != nil || secondRun.ID != "run-2" {
		t.Fatalf("单运行额度终止不应阻止创建新运行：%+v %v", secondRun, err)
	}
}

func TestEngineRateLimitRejectsOnlyCurrentStep(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			if call > 0 || input.Retest != nil {
				return nil, nil
			}
			return []planner.Suggestion{
				{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "核验主站 HTTP 基线响应", ExpectedSignals: []string{"状态码"}},
				{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "核验接口域名 DNS 解析基线", ExpectedSignals: []string{"解析记录"}},
				{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "核验内网地址 TLS 握手基线", ExpectedSignals: []string{"证书链"}},
			}, nil
		},
	})
	input := validCreateInput()
	input.MaxSteps = 10
	input.MaxStepsPerMinute = 1
	mustCreateRun(t, h, input)
	waitFor(t, 5*time.Second, "速率限制拒绝两条提案并完成后续检查", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || len(run.StepOrder) != 3 {
			return false
		}
		completed := len(stepsWithStatus(run, domain.StepStatusCompleted))
		rejected := stepsWithStatus(run, domain.StepStatusRejected)
		if completed != 1 || len(rejected) != 2 || len(h.planner.Calls()) < 3 || len(h.executor.Calls()) != 1 {
			return false
		}
		for _, step := range rejected {
			if step.ReasonCode != domain.ReasonRateLimited {
				return false
			}
		}
		for _, step := range run.Steps {
			if step.Status == domain.StepStatusCompleted && step.Correlation == nil {
				return false
			}
		}
		return true
	})
	time.Sleep(60 * time.Millisecond)
	run := loadRun(t, h, "run-1")
	if run.Stopped || countType(runEvents(t, h.store, "run-1"), domain.EventRunStopped) != 0 {
		t.Fatal("速率限制不应终止运行")
	}
	if h.svc.RunContext("run-1").Err() != nil {
		t.Fatal("速率限制不应取消运行上下文")
	}
	if len(run.Approvals) != 1 {
		t.Fatalf("批准次数期望 1，实际 %d", len(run.Approvals))
	}
	if len(h.planner.Calls()) < 3 || len(h.executor.Calls()) != 1 {
		t.Fatalf("稳定后调用次数变化：planner=%d executor=%d", len(h.planner.Calls()), len(h.executor.Calls()))
	}
	completedStep := run.Steps["step-1"]
	if completedStep.Status != domain.StepStatusCompleted || completedStep.Action != domain.ActionHTTPBaseline || completedStep.Receipt == nil || completedStep.Receipt.Status != "ok" {
		t.Fatalf("首个步骤应正常完成：%+v", completedStep)
	}
	if completedStep.Gate.ApprovedCount != 1 || completedStep.Gate.ApprovalsLastMinute != 1 {
		t.Fatalf("首个步骤闸门摘要错误：%+v", completedStep.Gate)
	}
	rejectedIDs := []string{}
	for _, stepID := range []string{"step-2", "step-3"} {
		step := run.Steps[stepID]
		if step == nil || step.Status != domain.StepStatusRejected || step.ReasonCode != domain.ReasonRateLimited {
			t.Fatalf("步骤 %s 应因速率限制被拒绝：%+v", stepID, step)
		}
		if !containsChinese(step.ReasonZh) || !strings.Contains(step.ReasonZh, "每分钟") || !step.RejectedAt.Equal(testBase) || step.Gate != (domain.GateSummary{}) {
			t.Fatalf("步骤 %s 速率拒绝字段错误：%+v", stepID, step)
		}
		rejectedIDs = append(rejectedIDs, stepID)
	}
	calls := h.planner.Calls()
	seenHints := []string{}
	for _, call := range calls[1:] {
		if call.Retest == nil {
			// 续测规划：不带复测提示（脚本返回空提案，不产生新步骤）
			if len(call.Recent) == 0 {
				t.Fatalf("续测规划应携带历史步骤：%+v", call)
			}
			continue
		}
		hint := call.Retest
		hinted, exists := run.Steps[hint.StepID]
		if !exists || hinted.ReasonCode != domain.ReasonRateLimited {
			t.Fatalf("速率拒绝复测提示指向无效步骤：%+v", hint)
		}
		if hint.ReasonCode != domain.ReasonRateLimited || !containsChinese(hint.ReasonZh) || hint.ReceiptStatus != "" || hint.Action != hinted.Action || hint.Target != hinted.Target {
			t.Fatalf("速率拒绝复测提示字段错误：%+v", hint)
		}
		if call.ApprovedSteps != 1 || call.RemainingSteps != 9 || call.MaxSteps != 10 {
			t.Fatalf("速率拒绝复测规划额度字段错误：%+v", call)
		}
		seenHints = append(seenHints, hint.StepID)
	}
	sort.Strings(seenHints)
	if !reflect.DeepEqual(seenHints, rejectedIDs) {
		t.Fatalf("复测提示应分别指向被拒步骤：期望 %v，实际 %v", rejectedIDs, seenHints)
	}

	registry := h.engine.Projections()
	findings := registry.Findings("run-1")
	if len(findings.Findings) != 1 || findings.Findings[0].StepID != "step-1" || findings.Findings[0].Classification != domain.ClassificationMissed {
		t.Fatalf("仅完成步骤应进入发现视图：%+v", findings.Findings)
	}
	coverage := registry.Coverage("run-1")
	expectedRow := projections.RunCoverage{RunID: "run-1", Missed: 1, Total: 1}
	if len(coverage.Runs) != 1 || coverage.Runs[0] != expectedRow {
		t.Fatalf("覆盖统计错误：%+v", coverage)
	}
}

func TestEngineRetestChainOnReceiptFailure(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			if input.Retest == nil {
				if call > 0 {
					return nil, nil // 续测规划返回空：保持本测试聚焦复测链
				}
				return []planner.Suggestion{
					{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "初始 HTTP 基线验证", ExpectedSignals: []string{"状态码"}},
				}, nil
			}
			switch input.Retest.Action {
			case domain.ActionHTTPBaseline:
				return []planner.Suggestion{
					{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "改用 DNS 基线复测", ExpectedSignals: []string{"解析记录"}},
				}, nil
			case domain.ActionDNSBaseline:
				return []planner.Suggestion{
					{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "改用 TLS 基线复测", ExpectedSignals: []string{"证书链"}},
				}, nil
			default:
				return []planner.Suggestion{
					{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "改用 HTTP 基线复测", ExpectedSignals: []string{"状态码"}},
				}, nil
			}
		},
		executorRespond: func(ctx context.Context, step runners.ApprovedStep, call int) (runners.Receipt, error) {
			return runners.Receipt{Status: "error", ElapsedMS: 5, Simulated: true}, nil
		},
	})
	input := validCreateInput()
	input.MaxSteps = 10
	input.MaxStepsPerMinute = 10
	mustCreateRun(t, h, input)
	waitFor(t, 5*time.Second, "错误回执触发两级复测后停止", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || len(run.StepOrder) != 3 {
			return false
		}
		for _, stepID := range run.StepOrder {
			step := run.Steps[stepID]
			if step.Status != domain.StepStatusCompleted || step.Correlation == nil || step.Receipt == nil || step.Receipt.Status != "error" {
				return false
			}
		}
		return len(h.planner.Calls()) == 4 && len(h.executor.Calls()) == 3 && len(h.engine.Projections().Timeline("run-1").Events) == 13
	})
	time.Sleep(60 * time.Millisecond)
	run := loadRun(t, h, "run-1")
	if len(h.planner.Calls()) != 4 || len(h.executor.Calls()) != 3 {
		t.Fatalf("复测链应在上限处稳定：planner=%d executor=%d", len(h.planner.Calls()), len(h.executor.Calls()))
	}
	if !reflect.DeepEqual(run.StepOrder, []string{"step-1", "step-2", "step-3"}) {
		t.Fatalf("步骤顺序错误：%v", run.StepOrder)
	}
	expected := []struct {
		stepID  string
		action  string
		target  string
		revises string
		depth   int
		method  string
		path    string
	}{
		{stepID: "step-1", action: domain.ActionHTTPBaseline, target: "example.com", revises: "", depth: 0, method: "GET", path: "/"},
		{stepID: "step-2", action: domain.ActionDNSBaseline, target: "api.example.org", revises: "step-1", depth: 1, method: "DNS", path: "api.example.org"},
		{stepID: "step-3", action: domain.ActionTLSBaseline, target: "10.0.0.5", revises: "step-2", depth: 2, method: "TLS", path: "10.0.0.5"},
	}
	for _, expectedStep := range expected {
		step := run.Steps[expectedStep.stepID]
		if step == nil {
			t.Fatalf("缺少步骤 %s", expectedStep.stepID)
		}
		if step.Action != expectedStep.action || step.Target != expectedStep.target || step.RevisesStepID != expectedStep.revises {
			t.Fatalf("步骤 %s 复测字段错误：%+v", expectedStep.stepID, step)
		}
		if step.Status != domain.StepStatusCompleted || step.Receipt == nil || step.Receipt.Status != "error" || step.Receipt.ElapsedMS != 5 || !step.Receipt.Simulated {
			t.Fatalf("步骤 %s 回执或状态错误：%+v", expectedStep.stepID, step)
		}
		if !step.CompletedAt.Equal(testBase) || step.Correlation == nil || step.Correlation.Classification != domain.ClassificationMissed {
			t.Fatalf("步骤 %s 时间或关联错误：%+v", expectedStep.stepID, step)
		}
		if depth := retestDepthOf(run, step.StepID); depth != expectedStep.depth {
			t.Fatalf("步骤 %s 复测深度期望 %d，实际 %d", expectedStep.stepID, expectedStep.depth, depth)
		}
	}
	if len(run.Approvals) != 3 {
		t.Fatalf("批准次数期望 3，实际 %d", len(run.Approvals))
	}

	execCalls := h.executor.Calls()
	sort.Slice(execCalls, func(i, j int) bool { return execCalls[i].StepID < execCalls[j].StepID })
	if len(execCalls) != len(expected) {
		t.Fatalf("执行器调用次数期望 %d，实际 %d", len(expected), len(execCalls))
	}
	for index, expectedStep := range expected {
		call := execCalls[index]
		if call.RunID != "run-1" || call.StepID != expectedStep.stepID || call.Action != expectedStep.action || call.Target != expectedStep.target || call.Method != expectedStep.method || call.Path != expectedStep.path || call.Body != nil {
			t.Fatalf("步骤 %s 执行器调用错误：%+v", expectedStep.stepID, call)
		}
	}

	planCalls := h.planner.Calls()
	if len(planCalls) != 4 {
		t.Fatalf("规划器调用次数期望 4（初始 + 两次复测 + 一次续测），实际 %d", len(planCalls))
	}
	if planCalls[0].Retest != nil || len(planCalls[0].Recent) != 0 || planCalls[0].ApprovedSteps != 0 || planCalls[0].RemainingSteps != 10 {
		t.Fatalf("初始规划输入错误：%+v", planCalls[0])
	}
	firstHint := planCalls[1].Retest
	if firstHint == nil || firstHint.StepID != "step-1" || firstHint.Action != domain.ActionHTTPBaseline || firstHint.Target != "example.com" || firstHint.ReceiptStatus != "error" || firstHint.ReasonCode != "" || firstHint.ReasonZh != "" {
		t.Fatalf("第一次复测提示错误：%+v", firstHint)
	}
	if planCalls[1].ApprovedSteps != 1 || planCalls[1].RemainingSteps != 9 || len(planCalls[1].Recent) != 1 {
		t.Fatalf("第一次复测规划输入错误：%+v", planCalls[1])
	}
	if recent := planCalls[1].Recent[0]; recent.StepID != "step-1" || recent.Action != domain.ActionHTTPBaseline || recent.Target != "example.com" || recent.Outcome != domain.StepStatusCompleted || recent.ReceiptStatus != "error" || recent.ReasonCode != "" {
		t.Fatalf("第一次复测最近步骤错误：%+v", recent)
	}
	secondHint := planCalls[2].Retest
	if secondHint == nil || secondHint.StepID != "step-2" || secondHint.Action != domain.ActionDNSBaseline || secondHint.Target != "api.example.org" || secondHint.ReceiptStatus != "error" {
		t.Fatalf("第二次复测提示错误：%+v", secondHint)
	}
	if planCalls[2].ApprovedSteps != 2 || planCalls[2].RemainingSteps != 8 || len(planCalls[2].Recent) != 2 {
		t.Fatalf("第二次复测规划输入错误：%+v", planCalls[2])
	}
	if recent := planCalls[2].Recent[0]; recent.StepID != "step-1" || recent.Outcome != domain.StepStatusCompleted || recent.ReceiptStatus != "error" {
		t.Fatalf("第二次复测最近步骤首项错误：%+v", recent)
	}
	if recent := planCalls[2].Recent[1]; recent.StepID != "step-2" || recent.Outcome != domain.StepStatusCompleted || recent.ReceiptStatus != "error" {
		t.Fatalf("第二次复测最近步骤次项错误：%+v", recent)
	}

	events := runEvents(t, h.store, "run-1")
	if got := countType(events, domain.EventStepRejected); got != 0 {
		t.Fatalf("复测链不应出现拒绝事件：%d", got)
	}
	if got := countType(events, domain.EventRunStopped); got != 0 {
		t.Fatalf("复测链不应终止运行：%d", got)
	}
	if countType(events, domain.EventStepProposed) != 3 || countType(events, domain.EventStepApproved) != 3 || countType(events, domain.EventStepCompleted) != 3 || countType(events, domain.EventTelemetryCorrelated) != 3 {
		t.Fatalf("复测链事件计数错误：%v", eventTypes(events))
	}

	registry := h.engine.Projections()
	findings := registry.Findings("run-1")
	if len(findings.Findings) != 3 {
		t.Fatalf("复测链发现数量期望 3，实际 %d", len(findings.Findings))
	}
	for index, finding := range findings.Findings {
		if finding.Classification != domain.ClassificationMissed || finding.NoteZh != "未检测到关联警报（检测缺口）" || finding.AlertIDs == nil || len(finding.AlertIDs) != 0 {
			t.Fatalf("第 %d 条发现字段错误：%+v", index, finding)
		}
		if finding.RunID != "run-1" || finding.StepID != expected[index].stepID || finding.Action != expected[index].action || finding.Target != expected[index].target {
			t.Fatalf("第 %d 条发现标识错误：%+v", index, finding)
		}
	}
	coverage := registry.Coverage("run-1")
	expectedCoverage := projections.RunCoverage{RunID: "run-1", Missed: 3, Total: 3}
	if len(coverage.Runs) != 1 || coverage.Runs[0] != expectedCoverage {
		t.Fatalf("复测链覆盖统计错误：%+v", coverage)
	}
}

func TestEngineRetestPerRunLimit(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			if call == 0 {
				return []planner.Suggestion{
					{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "初始 HTTP 基线", ExpectedSignals: []string{"状态码"}},
					{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "初始 DNS 基线", ExpectedSignals: []string{"解析记录"}},
					{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "初始 TLS 基线", ExpectedSignals: []string{"证书链"}},
				}, nil
			}
			if input.Retest == nil {
				return nil, nil
			}
			switch input.Retest.Action {
			case domain.ActionHTTPBaseline:
				return []planner.Suggestion{{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "HTTP 失败后改用 DNS 复测", ExpectedSignals: []string{"解析记录"}}}, nil
			case domain.ActionDNSBaseline:
				return []planner.Suggestion{{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "DNS 失败后改用 TLS 复测", ExpectedSignals: []string{"证书链"}}}, nil
			default:
				return []planner.Suggestion{{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "TLS 失败后改用 HTTP 复测", ExpectedSignals: []string{"状态码"}}}, nil
			}
		},
		executorRespond: func(ctx context.Context, step runners.ApprovedStep, call int) (runners.Receipt, error) {
			return runners.Receipt{Status: "error", ElapsedMS: 3, Simulated: true}, nil
		},
	})
	input := validCreateInput()
	input.MaxSteps = 30
	input.MaxStepsPerMinute = 30
	mustCreateRun(t, h, input)
	waitFor(t, 8*time.Second, "三次初始步骤与四次修订全部完成", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || len(run.StepOrder) != 7 {
			return false
		}
		for _, stepID := range run.StepOrder {
			step := run.Steps[stepID]
			if step.Status != domain.StepStatusCompleted || step.Correlation == nil || step.Receipt == nil || step.Receipt.Status != "error" {
				return false
			}
		}
		return len(h.planner.Calls()) >= 6 && len(h.executor.Calls()) == 7 && len(h.engine.Projections().Findings("run-1").Findings) == 7
	})
	time.Sleep(80 * time.Millisecond)
	run := loadRun(t, h, "run-1")
	if run.Stopped || countType(runEvents(t, h.store, "run-1"), domain.EventRunStopped) != 0 {
		t.Fatal("复测上限不应终止运行")
	}
	if len(h.planner.Calls()) < 6 || len(h.executor.Calls()) != 7 {
		t.Fatalf("达到每运行复测上限后调用次数应稳定：planner=%d executor=%d", len(h.planner.Calls()), len(h.executor.Calls()))
	}
	if len(run.StepOrder) != 7 || len(run.Approvals) != 7 {
		t.Fatalf("步骤或批准数量错误：steps=%d approvals=%d", len(run.StepOrder), len(run.Approvals))
	}
	revisions := 0
	maxDepth := 0
	for _, stepID := range run.StepOrder {
		step := run.Steps[stepID]
		if step.Status != domain.StepStatusCompleted || step.Receipt == nil || step.Receipt.Status != "error" || step.Correlation == nil || step.Correlation.Classification != domain.ClassificationMissed {
			t.Fatalf("步骤 %s 状态错误：%+v", stepID, step)
		}
		depth := retestDepthOf(run, stepID)
		if depth > maxDepth {
			maxDepth = depth
		}
		if depth > 2 {
			t.Fatalf("步骤 %s 复测深度超过上限：%d", stepID, depth)
		}
		if step.RevisesStepID == "" {
			if depth != 0 {
				t.Fatalf("初始步骤 %s 深度应为 0：%d", stepID, depth)
			}
			continue
		}
		revisions++
		parent, exists := run.Steps[step.RevisesStepID]
		if !exists {
			t.Fatalf("修订步骤 %s 引用了不存在的步骤 %s", stepID, step.RevisesStepID)
		}
		if parent.Action == step.Action {
			t.Fatalf("修订步骤 %s 与父步骤 %s 使用相同基线类型：%s", stepID, parent.StepID, step.Action)
		}
		if parent.Status != domain.StepStatusCompleted {
			t.Fatalf("修订步骤 %s 的父步骤未完成：%+v", stepID, parent)
		}
	}
	if revisions != 4 {
		t.Fatalf("修订步骤数量期望 4，实际 %d", revisions)
	}
	if maxDepth != 2 {
		t.Fatalf("应存在深度为 2 的修订步骤，实际最大深度 %d", maxDepth)
	}
	initialActions := map[string]bool{}
	for _, stepID := range run.StepOrder[:3] {
		initialActions[run.Steps[stepID].Action] = true
	}
	if len(initialActions) != 3 {
		t.Fatalf("三条初始步骤应覆盖三类基线：%v", initialActions)
	}

	planCalls := h.planner.Calls()
	if planCalls[0].Retest != nil || len(planCalls[0].Recent) != 0 {
		t.Fatalf("初始规划输入错误：%+v", planCalls[0])
	}
	retests := 0
	for index := 1; index < len(planCalls); index++ {
		call := planCalls[index]
		if call.Retest == nil {
			continue // 续测规划：不带复测提示（脚本返回空提案）
		}
		retests++
		hinted, exists := run.Steps[call.Retest.StepID]
		if !exists || hinted.Status != domain.StepStatusCompleted || hinted.Receipt == nil || hinted.Receipt.Status != "error" {
			t.Fatalf("第 %d 次复测提示指向无效步骤：%+v", index, call.Retest)
		}
		if call.Retest.Action != hinted.Action || call.Retest.Target != hinted.Target || call.Retest.ReceiptStatus != "error" || call.Retest.ReasonCode != "" {
			t.Fatalf("第 %d 次复测提示字段错误：%+v", index, call.Retest)
		}
	}
	if retests != 4 {
		t.Fatalf("复测规划次数期望 4，实际 %d", retests)
	}

	events := runEvents(t, h.store, "run-1")
	if countType(events, domain.EventRunStopped) != 0 || countType(events, domain.EventStepRejected) != 0 {
		t.Fatalf("复测上限路径不应出现终止或拒绝事件：%v", eventTypes(events))
	}
	if countType(events, domain.EventStepProposed) != 7 || countType(events, domain.EventStepApproved) != 7 || countType(events, domain.EventStepCompleted) != 7 || countType(events, domain.EventTelemetryCorrelated) != 7 {
		t.Fatalf("复测上限路径事件计数错误：%v", eventTypes(events))
	}
	if len(events) != 29 {
		t.Fatalf("运行事件总数期望 29，实际 %d", len(events))
	}
	registry := h.engine.Projections()
	if len(registry.Timeline("run-1").Events) != 29 {
		t.Fatalf("投影时间线事件数期望 29，实际 %d", len(registry.Timeline("run-1").Events))
	}
	coverage := registry.Coverage("run-1")
	expectedCoverage := projections.RunCoverage{RunID: "run-1", Missed: 7, Total: 7}
	if len(coverage.Runs) != 1 || coverage.Runs[0] != expectedCoverage {
		t.Fatalf("复测上限路径覆盖统计错误：%+v", coverage)
	}
}

func TestEngineKillSwitchCancelsInFlightExecution(t *testing.T) {
	cases := []struct {
		name           string
		target         string
		wantStopped    int
		wantRun2Stop   bool
		wantGlobalKill bool
	}{
		{name: "按运行触发Kill switch", target: "run-1", wantStopped: 1, wantRun2Stop: false, wantGlobalKill: false},
		{name: "全局触发Kill switch", target: "", wantStopped: 2, wantRun2Stop: true, wantGlobalKill: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			started := make(chan string, 4)
			canceled := make(chan string, 4)
			h := newTestHarness(t, harnessOptions{
				startEngine: true,
				plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
					if input.RunID == "run-1" && input.Retest == nil {
						return []planner.Suggestion{
							{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "核验阻塞中的基线执行", ExpectedSignals: []string{"状态码"}},
						}, nil
					}
					return nil, nil
				},
				executorRespond: func(ctx context.Context, step runners.ApprovedStep, call int) (runners.Receipt, error) {
					started <- step.RunID + "/" + step.StepID
					<-ctx.Done()
					canceled <- step.RunID + "/" + step.StepID
					return runners.Receipt{}, ctx.Err()
				},
			})
			mustCreateRun(t, h, validCreateInput())
			mustCreateRun(t, h, validCreateInput())
			select {
			case got := <-started:
				if got != "run-1/step-1" {
					t.Fatalf("阻塞执行标识错误：%q", got)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("等待在途执行启动超时")
			}
			stopped, err := h.svc.TriggerKillSwitch(context.Background(), tc.target)
			if err != nil || stopped != tc.wantStopped {
				t.Fatalf("Kill switch 返回错误：stopped=%d err=%v（期望 %d）", stopped, err, tc.wantStopped)
			}
			select {
			case got := <-canceled:
				if got != "run-1/step-1" {
					t.Fatalf("被取消执行标识错误：%q", got)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("Kill switch 后未取消在途执行")
			}
			waitFor(t, 3*time.Second, "run-1 事件流稳定为终止状态", func() bool {
				events := runEvents(t, h.store, "run-1")
				return len(events) == 4 && countType(events, domain.EventRunStopped) == 1
			})
			time.Sleep(40 * time.Millisecond)

			run1 := loadRun(t, h, "run-1")
			if !run1.Stopped || run1.StopReason != domain.StopReasonKillSwitch || !run1.StoppedAt.Equal(testBase) {
				t.Fatalf("run-1 未按 Kill switch 终止：%+v", run1)
			}
			step := run1.Steps["step-1"]
			if step == nil || step.Status != domain.StepStatusApproved || step.Receipt != nil || step.Correlation != nil || !step.CompletedAt.IsZero() {
				t.Fatalf("在途步骤不应写入完成回执：%+v", step)
			}
			run1Events := runEvents(t, h.store, "run-1")
			if got := eventTypes(run1Events); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventStepProposed, domain.EventStepApproved, domain.EventRunStopped}) {
				t.Fatalf("run-1 终止事件序列错误：%v", got)
			}
			if countType(run1Events, domain.EventStepCompleted) != 0 || countType(run1Events, domain.EventStepRejected) != 0 {
				t.Fatalf("终止后不应写入完成或拒绝事件：%v", eventTypes(run1Events))
			}
			if _, err := h.svc.ProposeStep(context.Background(), validProposal("run-1")); !errors.Is(err, ErrRunStopped) {
				t.Fatalf("已终止运行不应接受新提案：%v", err)
			}
			if !errors.Is(h.svc.RunContext("run-1").Err(), context.Canceled) {
				t.Fatal("run-1 上下文应已取消")
			}

			if tc.wantRun2Stop {
				run2 := loadRun(t, h, "run-2")
				if !run2.Stopped || run2.StopReason != domain.StopReasonKillSwitch {
					t.Fatalf("全局 Kill switch 应终止 run-2：%+v", run2)
				}
				if got := eventTypes(runEvents(t, h.store, "run-2")); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventRunStopped}) {
					t.Fatalf("run-2 事件序列错误：%v", got)
				}
				if !errors.Is(h.svc.RunContext("run-2").Err(), context.Canceled) {
					t.Fatal("run-2 上下文应已取消")
				}
				if !h.svc.KillSwitchActive() {
					t.Fatal("全局 Kill switch 应保持激活")
				}
				if _, err := h.svc.CreateRun(context.Background(), validCreateInput()); !errors.Is(err, ErrKillSwitchActive) {
					t.Fatalf("全局 Kill switch 后不应允许创建运行：%v", err)
				}
				if again, err := h.svc.TriggerKillSwitch(context.Background(), ""); err != nil || again != 0 {
					t.Fatalf("重复全局 Kill switch 应返回 0：stopped=%d err=%v", again, err)
				}
				if err := h.engine.TriggerPlan(context.Background(), "run-2"); !errors.Is(err, ErrRunStopped) {
					t.Fatalf("已终止运行不应触发规划：%v", err)
				}
				return
			}

			run2 := loadRun(t, h, "run-2")
			if run2.Stopped {
				t.Fatalf("按运行触发 Kill switch 不应影响 run-2：%+v", run2)
			}
			if got := eventTypes(runEvents(t, h.store, "run-2")); !reflect.DeepEqual(got, []string{domain.EventRunCreated}) {
				t.Fatalf("run-2 事件序列错误：%v", got)
			}
			if h.svc.KillSwitchActive() {
				t.Fatal("按运行触发 Kill switch 不应激活全局开关")
			}
			if err := h.engine.TriggerPlan(context.Background(), "run-2"); err != nil {
				t.Fatalf("活跃运行应允许触发规划：%v", err)
			}
			third, err := h.svc.CreateRun(context.Background(), validCreateInput())
			if err != nil || third.ID != "run-3" {
				t.Fatalf("按运行触发 Kill switch 后应允许创建新运行：%+v %v", third, err)
			}
			waitFor(t, 3*time.Second, "run-2 规划调用完成", func() bool {
				count := 0
				for _, call := range h.planner.Calls() {
					if call.RunID == "run-2" && call.Retest == nil {
						count++
					}
				}
				return count >= 2
			})
		})
	}
}

func TestEngineStartReplaysHistoryAndTriggerPlan(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: false,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			if input.RunID == "run-1" && input.Retest == nil && call == 0 {
				return []planner.Suggestion{
					{Action: domain.ActionDNSBaseline, Target: "api.example.org", Rationale: "补全 DNS 基线验证", ExpectedSignals: []string{"解析记录"}},
				}, nil
			}
			return nil, nil
		},
	})
	mustCreateRun(t, h, validCreateInput())
	completed := addCompletedStep(t, h, "run-1", domain.ActionHTTPBaseline, "example.com")
	if err := h.svc.RecordCorrelation(context.Background(), CorrelationInput{
		RunID:          "run-1",
		StepID:         completed.StepID,
		AlertIDs:       nil,
		Classification: domain.ClassificationMissed,
		Window:         domain.Window{Start: testBase, End: testBase.Add(2 * time.Minute)},
	}); err != nil {
		t.Fatalf("写入历史关联失败：%v", err)
	}
	mustCreateRun(t, h, validCreateInput())
	if stopped, err := h.svc.TriggerKillSwitch(context.Background(), "run-2"); err != nil || stopped != 1 {
		t.Fatalf("终止 run-2 失败：stopped=%d err=%v", stopped, err)
	}
	if callsBefore := h.planner.Calls(); len(callsBefore) != 0 {
		t.Fatalf("未启动引擎时不应调用规划器：%d", len(callsBefore))
	}

	if err := h.engine.Start(context.Background()); err != nil {
		t.Fatalf("启动引擎失败：%v", err)
	}
	if len(h.planner.Calls()) != 0 {
		t.Fatalf("启动重放历史事件不应自动触发规划：%d", len(h.planner.Calls()))
	}
	registry := h.engine.Projections()
	run1Timeline := registry.Timeline("run-1")
	if len(run1Timeline.Events) != 5 {
		t.Fatalf("run-1 历史时间线期望 5 条，实际 %d", len(run1Timeline.Events))
	}
	expectedRun1Types := []string{domain.EventRunCreated, domain.EventStepProposed, domain.EventStepApproved, domain.EventStepCompleted, domain.EventTelemetryCorrelated}
	if got := eventTypesFromTimeline(run1Timeline.Events); !reflect.DeepEqual(got, expectedRun1Types) {
		t.Fatalf("run-1 历史时间线类型错误：%v", got)
	}
	run2Timeline := registry.Timeline("run-2")
	if len(run2Timeline.Events) != 2 {
		t.Fatalf("run-2 历史时间线期望 2 条，实际 %d", len(run2Timeline.Events))
	}
	if got := eventTypesFromTimeline(run2Timeline.Events); !reflect.DeepEqual(got, []string{domain.EventRunCreated, domain.EventRunStopped}) {
		t.Fatalf("run-2 历史时间线类型错误：%v", got)
	}
	run1Findings := registry.Findings("run-1")
	if len(run1Findings.Findings) != 1 {
		t.Fatalf("run-1 历史发现期望 1 条，实际 %d", len(run1Findings.Findings))
	}
	historicFinding := run1Findings.Findings[0]
	if historicFinding.StepID != "step-1" || historicFinding.Classification != domain.ClassificationMissed || historicFinding.Action != domain.ActionHTTPBaseline || historicFinding.Target != "example.com" || historicFinding.NoteZh != "未检测到关联警报（检测缺口）" {
		t.Fatalf("历史发现字段错误：%+v", historicFinding)
	}
	if historicFinding.AlertIDs == nil || len(historicFinding.AlertIDs) != 0 {
		t.Fatalf("历史发现警报列表应为非 nil 空切片：%#v", historicFinding.AlertIDs)
	}
	run1Coverage := registry.Coverage("run-1")
	expectedRun1Coverage := projections.RunCoverage{RunID: "run-1", Missed: 1, Total: 1}
	if len(run1Coverage.Runs) != 1 || run1Coverage.Runs[0] != expectedRun1Coverage {
		t.Fatalf("run-1 历史覆盖错误：%+v", run1Coverage)
	}
	if run1Coverage.Overall != (projections.CoverageCounts{Missed: 1, Total: 1}) {
		t.Fatalf("run-1 单运行覆盖汇总错误：%+v", run1Coverage.Overall)
	}
	run2Coverage := registry.Coverage("run-2")
	if len(run2Coverage.Runs) != 1 || run2Coverage.Runs[0] != (projections.RunCoverage{RunID: "run-2"}) || run2Coverage.Overall != (projections.CoverageCounts{}) {
		t.Fatalf("run-2 历史覆盖应为零值：%+v", run2Coverage)
	}
	allCoverage := registry.Coverage("")
	if len(allCoverage.Runs) != 1 || allCoverage.Runs[0] != expectedRun1Coverage || allCoverage.Overall != (projections.CoverageCounts{Missed: 1, Total: 1}) {
		t.Fatalf("历史全局覆盖错误：%+v", allCoverage)
	}
	if err := h.engine.Start(context.Background()); err == nil || !strings.Contains(err.Error(), "引擎已启动") {
		t.Fatalf("重复启动引擎应被拒绝：%v", err)
	}
	if err := h.engine.TriggerPlan(context.Background(), "run-2"); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("已终止运行不应触发规划：%v", err)
	}
	if err := h.engine.TriggerPlan(context.Background(), "missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("未知运行触发规划应返回 ErrRunNotFound：%v", err)
	}
	if err := h.engine.TriggerPlan(context.Background(), "run-1"); err != nil {
		t.Fatalf("触发历史运行规划失败：%v", err)
	}
	waitFor(t, 5*time.Second, "触发规划后新步骤完成并完成关联", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || len(run.StepOrder) != 2 {
			return false
		}
		for _, stepID := range run.StepOrder {
			step := run.Steps[stepID]
			if step.Status != domain.StepStatusCompleted || step.Correlation == nil {
				return false
			}
		}
		return len(h.planner.Calls()) == 2 && len(h.executor.Calls()) == 1 &&
			len(registry.Findings("run-1").Findings) == 2 &&
			len(registry.Timeline("run-1").Events) == 9
	})

	planCalls := h.planner.Calls()
	if len(planCalls) != 2 {
		t.Fatalf("触发规划后规划器调用次数期望 2（触发规划 + 批次结束续测），实际 %d", len(planCalls))
	}
	planInput := planCalls[0]
	if planInput.RunID != "run-1" || planInput.EngagementID != "eng-001" || planInput.MaxSteps != 10 || planInput.ApprovedSteps != 1 || planInput.RemainingSteps != 9 || planInput.Retest != nil {
		t.Fatalf("触发规划输入字段错误：%+v", planInput)
	}
	if !reflect.DeepEqual(planInput.Allowlist, []string{"example.com", "*.example.org", "10.0.0.0/8"}) || planInput.WindowStart != "2026-07-01T09:00:00Z" || planInput.WindowEnd != "2026-07-01T12:00:00Z" {
		t.Fatalf("触发规划输入范围错误：%+v", planInput)
	}
	if len(planInput.Recent) != 1 {
		t.Fatalf("触发规划最近步骤期望 1 条，实际 %d", len(planInput.Recent))
	}
	if recent := planInput.Recent[0]; recent.StepID != "step-1" || recent.Action != domain.ActionHTTPBaseline || recent.Target != "example.com" || recent.Outcome != domain.StepStatusCompleted || recent.ReceiptStatus != "ok" || recent.ReasonCode != "" || recent.ReasonZh != "" {
		t.Fatalf("触发规划最近步骤字段错误：%+v", recent)
	}

	run := loadRun(t, h, "run-1")
	secondStep := run.Steps["step-2"]
	if secondStep == nil || secondStep.Action != domain.ActionDNSBaseline || secondStep.Target != "api.example.org" || secondStep.Rationale != "补全 DNS 基线验证" || secondStep.RevisesStepID != "" {
		t.Fatalf("触发规划产生的新步骤错误：%+v", secondStep)
	}
	if secondStep.Status != domain.StepStatusCompleted || secondStep.Receipt == nil || secondStep.Receipt.ElapsedMS != 4 || secondStep.Receipt.Status != "ok" || !secondStep.Receipt.Simulated {
		t.Fatalf("触发规划产生的新步骤回执错误：%+v", secondStep)
	}
	if secondStep.Correlation == nil || secondStep.Correlation.Classification != domain.ClassificationMissed || !secondStep.Correlation.Window.Start.Equal(testBase) || !secondStep.Correlation.Window.End.Equal(testBase.Add(2*time.Minute)) {
		t.Fatalf("触发规划产生的新步骤关联错误：%+v", secondStep.Correlation)
	}
	run1Coverage = registry.Coverage("run-1")
	expectedRun1Coverage = projections.RunCoverage{RunID: "run-1", Missed: 2, Total: 2}
	if len(run1Coverage.Runs) != 1 || run1Coverage.Runs[0] != expectedRun1Coverage || run1Coverage.Overall != (projections.CoverageCounts{Missed: 2, Total: 2}) {
		t.Fatalf("触发规划后覆盖统计错误：%+v", run1Coverage)
	}
	run1Findings = registry.Findings("run-1")
	if len(run1Findings.Findings) != 2 || run1Findings.Findings[0].StepID != "step-1" || run1Findings.Findings[1].StepID != "step-2" {
		t.Fatalf("触发规划后发现视图错误：%+v", run1Findings.Findings)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := h.engine.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("关闭引擎失败：%v", err)
	}
	stoppedRun1 := loadRun(t, h, "run-1")
	if !stoppedRun1.Stopped || stoppedRun1.StopReason != domain.StopReasonShutdown || !stoppedRun1.StoppedAt.Equal(testBase) {
		t.Fatalf("停机应终止 run-1：%+v", stoppedRun1)
	}
	stoppedRun2 := loadRun(t, h, "run-2")
	if !stoppedRun2.Stopped || stoppedRun2.StopReason != domain.StopReasonKillSwitch {
		t.Fatalf("停机不应改写 run-2 的终止原因：%+v", stoppedRun2)
	}
	if countType(runEvents(t, h.store, "run-1"), domain.EventRunStopped) != 1 {
		t.Fatal("停机应恰好追加一条终止事件")
	}
	if err := h.engine.TriggerPlan(context.Background(), "run-1"); !errors.Is(err, ErrRunStopped) {
		t.Fatalf("停机后不应触发规划：%v", err)
	}
	if err := h.engine.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("重复关闭引擎应返回 nil：%v", err)
	}
}

func TestEngineTriggerPlanWithoutPlanner(t *testing.T) {
	h := newTestHarness(t, harnessOptions{})
	mustCreateRun(t, h, validCreateInput())
	empty := NewEngine(EngineOptions{Service: h.svc, Bus: h.bus})
	err := empty.TriggerPlan(context.Background(), "run-1")
	if err == nil || !IsValidationError(err) || !strings.Contains(err.Error(), "规划子代理未配置") {
		t.Fatalf("未配置规划器应返回中文校验错误：%v", err)
	}
	if err := h.engine.TriggerPlan(context.Background(), "missing"); !errors.Is(err, ErrRunNotFound) {
		t.Fatalf("未知运行触发规划应返回 ErrRunNotFound：%v", err)
	}
}

func TestBuildPlanInputAdaptiveEvidence(t *testing.T) {
	windowStart := testBase.Add(-time.Hour)
	windowEnd := testBase.Add(2 * time.Hour)
	stepRejected := &domain.Step{
		StepID: "step-1", Action: domain.ActionHTTPBaseline, Target: "example.com",
		Status: domain.StepStatusRejected, ReasonCode: domain.ReasonTargetNotAllowed, ReasonZh: "目标不在授权允许列表内，拒绝执行步骤",
	}
	stepNoisy := &domain.Step{
		StepID: "step-2", Action: domain.ActionDNSBaseline, Target: "api.example.org",
		Status: domain.StepStatusCompleted, Receipt: &domain.Receipt{Status: "ok", Simulated: true, Tool: "dig"},
		Correlation: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a-1", "a-2"}},
	}
	stepFailed := &domain.Step{
		StepID: "step-3", Action: domain.ActionHTTPBaseline, Target: "example.com",
		Status:      domain.StepStatusCompleted,
		Receipt:     &domain.Receipt{Status: "failed", ErrorZh: "连接被拒绝", Tool: "curl"},
		Correlation: &domain.Correlation{Classification: domain.ClassificationMissed, AlertIDs: []string{}},
	}
	run := &domain.Run{
		ID:           "run-1",
		EngagementID: "eng-001",
		Scope: domain.ScopeSnapshot{
			Allowlist: []string{"example.com", "*.example.org"},
			Window:    domain.Window{Start: windowStart, End: windowEnd},
			MaxSteps:  10, MaxStepsPerMinute: 5,
		},
		Steps:     map[string]*domain.Step{"step-1": stepRejected, "step-2": stepNoisy, "step-3": stepFailed},
		StepOrder: []string{"step-1", "step-2", "step-3"},
		Approvals: []time.Time{testBase, testBase},
	}
	hint := buildRetestHint(stepFailed)
	if hint == nil || hint.StepID != "step-3" || hint.Action != domain.ActionHTTPBaseline || hint.Target != "example.com" ||
		hint.ReceiptStatus != "failed" || hint.ReceiptError != "连接被拒绝" || hint.Tool != "curl" ||
		hint.CorrelationClassification != domain.ClassificationMissed || hint.AlertCount != 0 {
		t.Fatalf("复测提示证据字段错误：%+v", hint)
	}
	input := buildPlanInput(run, hint, []string{domain.ActionHTTPBaseline})
	if input.Retest != hint || input.ApprovedSteps != 2 || input.RemainingSteps != 8 {
		t.Fatalf("规划输入基础字段错误：%+v", input)
	}
	if len(input.Recent) != 3 {
		t.Fatalf("最近步骤数量期望 3，实际 %d", len(input.Recent))
	}
	if recent := input.Recent[0]; recent.StepID != "step-1" || recent.Outcome != domain.StepStatusRejected || recent.ReasonCode != domain.ReasonTargetNotAllowed || recent.CorrelationClassification != "" {
		t.Fatalf("最近步骤首项字段错误：%+v", recent)
	}
	if recent := input.Recent[1]; recent.StepID != "step-2" || recent.ReceiptStatus != "ok" || recent.Tool != "dig" || recent.CorrelationClassification != domain.ClassificationNoisy || recent.AlertCount != 2 {
		t.Fatalf("最近步骤次项证据字段错误：%+v", recent)
	}
	if recent := input.Recent[2]; recent.StepID != "step-3" || recent.ReceiptStatus != "failed" || recent.ReceiptError != "连接被拒绝" || recent.Tool != "curl" || recent.CorrelationClassification != domain.ClassificationMissed || recent.AlertCount != 0 {
		t.Fatalf("最近步骤末项证据字段错误：%+v", recent)
	}
	if len(input.Attempted) != 2 {
		t.Fatalf("attempted 应去重为 2 条，实际 %d：%+v", len(input.Attempted), input.Attempted)
	}
	if item := input.Attempted[0]; item.Action != domain.ActionDNSBaseline || item.Target != "api.example.org" || item.Outcome != domain.StepStatusCompleted || item.ReceiptStatus != "ok" || item.CorrelationClassification != domain.ClassificationNoisy {
		t.Fatalf("attempted 首项字段错误：%+v", item)
	}
	if item := input.Attempted[1]; item.Action != domain.ActionHTTPBaseline || item.Target != "example.com" || item.Outcome != domain.StepStatusCompleted || item.ReceiptStatus != "failed" || item.CorrelationClassification != domain.ClassificationMissed {
		t.Fatalf("attempted 末项应保留最新一次尝试：%+v", item)
	}
	if len(input.Gaps) != 2 {
		t.Fatalf("gaps 数量期望 2，实际 %d：%+v", len(input.Gaps), input.Gaps)
	}
	if gap := input.Gaps[0]; gap.StepID != "step-2" || gap.Action != domain.ActionDNSBaseline || gap.Target != "api.example.org" || gap.Classification != domain.ClassificationNoisy || gap.AlertCount != 2 {
		t.Fatalf("gaps 首项字段错误：%+v", gap)
	}
	if gap := input.Gaps[1]; gap.StepID != "step-3" || gap.Classification != domain.ClassificationMissed || gap.AlertCount != 0 {
		t.Fatalf("gaps 次项字段错误：%+v", gap)
	}
}

func TestEnginePlannerSkipsDuplicateContinuationProposals(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			switch call {
			case 0:
				return []planner.Suggestion{
					{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "初始 HTTP 基线验证", ExpectedSignals: []string{"状态码"}},
				}, nil
			case 1:
				return []planner.Suggestion{
					{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "重复 HTTP 基线验证", ExpectedSignals: []string{"状态码"}},
					{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "补充 TLS 基线验证", ExpectedSignals: []string{"证书链"}},
					{Action: domain.ActionTLSBaseline, Target: "10.0.0.5", Rationale: "同批次重复 TLS 提案", ExpectedSignals: []string{"证书链"}},
				}, nil
			default:
				return nil, nil
			}
		},
	})
	mustCreateRun(t, h, validCreateInput())
	waitFor(t, 5*time.Second, "重复提案被过滤且新提案完成", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || len(run.StepOrder) != 2 || len(h.planner.Calls()) < 3 {
			return false
		}
		for _, stepID := range run.StepOrder {
			step := run.Steps[stepID]
			if step.Status != domain.StepStatusCompleted || step.Correlation == nil {
				return false
			}
		}
		return true
	})
	time.Sleep(60 * time.Millisecond)
	run := loadRun(t, h, "run-1")
	if !reflect.DeepEqual(run.StepOrder, []string{"step-1", "step-2"}) {
		t.Fatalf("重复提案不应生成新步骤：%v", run.StepOrder)
	}
	second := run.Steps["step-2"]
	if second.Action != domain.ActionTLSBaseline || second.Target != "10.0.0.5" || second.Rationale != "补充 TLS 基线验证" {
		t.Fatalf("非重复提案步骤字段错误：%+v", second)
	}
	calls := h.planner.Calls()
	if len(calls) != 3 {
		t.Fatalf("规划器调用次数期望 3，实际 %d", len(calls))
	}
	hasHTTPAttempt := false
	for _, item := range calls[1].Attempted {
		if item.Action == domain.ActionHTTPBaseline && item.Target == "example.com" && item.Outcome == domain.StepStatusCompleted && item.ReceiptStatus == "ok" {
			hasHTTPAttempt = true
		}
	}
	if !hasHTTPAttempt {
		t.Fatalf("续测规划 attempted 缺少已完成步骤：%+v", calls[1].Attempted)
	}
	if len(calls[1].Gaps) != 1 || calls[1].Gaps[0].StepID != "step-1" || calls[1].Gaps[0].Classification != domain.ClassificationMissed {
		t.Fatalf("续测规划 gaps 缺少漏检证据：%+v", calls[1].Gaps)
	}
}

func TestEngineRejectionRetestExhaustionContinues(t *testing.T) {
	h := newTestHarness(t, harnessOptions{
		startEngine: true,
		plannerScript: func(call int, input planner.PlanInput) ([]planner.Suggestion, error) {
			if input.Retest == nil {
				switch call {
				case 0:
					return []planner.Suggestion{
						{Action: domain.ActionHTTPBaseline, Target: "outside.example.net", Rationale: "初始越界提案", ExpectedSignals: []string{"状态码"}},
					}, nil
				case 3:
					return []planner.Suggestion{
						{Action: domain.ActionHTTPBaseline, Target: "example.com", Rationale: "复测链耗尽后继续规划", ExpectedSignals: []string{"状态码"}},
					}, nil
				default:
					return nil, nil
				}
			}
			switch input.Retest.Action {
			case domain.ActionHTTPBaseline:
				return []planner.Suggestion{
					{Action: domain.ActionDNSBaseline, Target: "outside.example.net", Rationale: "HTTP 被拒后改用 DNS 复测", ExpectedSignals: []string{"解析记录"}},
				}, nil
			case domain.ActionDNSBaseline:
				return []planner.Suggestion{
					{Action: domain.ActionTLSBaseline, Target: "outside.example.net", Rationale: "DNS 被拒后改用 TLS 复测", ExpectedSignals: []string{"证书链"}},
				}, nil
			default:
				return []planner.Suggestion{
					{Action: domain.ActionHTTPBaseline, Target: "outside.example.net", Rationale: "TLS 被拒后改用 HTTP 复测", ExpectedSignals: []string{"状态码"}},
				}, nil
			}
		},
	})
	input := validCreateInput()
	input.MaxSteps = 10
	input.MaxStepsPerMinute = 10
	mustCreateRun(t, h, input)
	waitFor(t, 5*time.Second, "复测链耗尽后继续规划并完成新步骤", func() bool {
		run, err := h.svc.LoadRun(context.Background(), "run-1")
		if err != nil || len(run.StepOrder) != 4 || len(h.planner.Calls()) < 5 {
			return false
		}
		last := run.Steps["step-4"]
		return last != nil && last.Status == domain.StepStatusCompleted && last.Correlation != nil
	})
	time.Sleep(60 * time.Millisecond)
	run := loadRun(t, h, "run-1")
	if !reflect.DeepEqual(run.StepOrder, []string{"step-1", "step-2", "step-3", "step-4"}) {
		t.Fatalf("步骤顺序错误：%v", run.StepOrder)
	}
	for _, stepID := range []string{"step-1", "step-2", "step-3"} {
		step := run.Steps[stepID]
		if step.Status != domain.StepStatusRejected || step.ReasonCode != domain.ReasonTargetNotAllowed {
			t.Fatalf("步骤 %s 应因目标越界被拒绝：%+v", stepID, step)
		}
	}
	if run.Steps["step-2"].RevisesStepID != "step-1" || run.Steps["step-3"].RevisesStepID != "step-2" {
		t.Fatalf("复测链引用错误：%+v / %+v", run.Steps["step-2"], run.Steps["step-3"])
	}
	continued := run.Steps["step-4"]
	if continued.Action != domain.ActionHTTPBaseline || continued.Target != "example.com" || continued.RevisesStepID != "" || continued.Rationale != "复测链耗尽后继续规划" {
		t.Fatalf("复测链耗尽后的新步骤字段错误：%+v", continued)
	}
	if run.Stopped || len(run.Approvals) != 1 {
		t.Fatalf("复测耗尽不应终止运行且仅最新步骤获批：stopped=%v approvals=%d", run.Stopped, len(run.Approvals))
	}
	calls := h.planner.Calls()
	if len(calls) != 5 {
		t.Fatalf("规划器调用次数期望 5，实际 %d", len(calls))
	}
	if calls[3].Retest != nil {
		t.Fatalf("复测链耗尽后的续测规划不应携带 retest：%+v", calls[3].Retest)
	}
}

func eventTypesFromTimeline(events []projections.TimelineEvent) []string {
	types := make([]string, 0, len(events))
	for _, ev := range events {
		types = append(types, ev.Type)
	}
	return types
}
