package projections

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
)

var projBase = time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC)

func payloadOf(t *testing.T, value any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("序列化载荷失败：%v", err)
	}
	return raw
}

func makeEv(t *testing.T, id, streamID string, version int64, eventType string, payload any) eventstore.Event {
	t.Helper()
	return eventstore.Event{
		ID:         id,
		StreamID:   streamID,
		Version:    version,
		Type:       eventType,
		Payload:    payloadOf(t, payload),
		RecordedAt: projBase,
	}
}

func rawEv(id, streamID string, version int64, eventType, raw string) eventstore.Event {
	return eventstore.Event{
		ID:         id,
		StreamID:   streamID,
		Version:    version,
		Type:       eventType,
		Payload:    json.RawMessage(raw),
		RecordedAt: projBase,
	}
}

func runCreatedPayload(runID, engagementID string, createdAt time.Time) domain.RunCreated {
	return domain.RunCreated{
		RunID:        runID,
		EngagementID: engagementID,
		Scope: domain.ScopeSnapshot{
			EngagementID:      engagementID,
			Allowlist:         []string{"example.com", "*.example.com"},
			Window:            domain.Window{Start: projBase.Add(-time.Hour), End: projBase.Add(4 * time.Hour)},
			OwnershipVerified: true,
			MaxSteps:          10,
			MaxStepsPerMinute: 5,
			VerifiedAt:        projBase,
		},
		CreatedAt: createdAt,
	}
}

func proposedPayload(runID, stepID, action, target, rationale string, at time.Time) domain.StepProposed {
	return domain.StepProposed{
		RunID:           runID,
		StepID:          stepID,
		ProposalID:      "prop-" + stepID,
		Agent:           "planner",
		Action:          action,
		Target:          target,
		Rationale:       rationale,
		ExpectedSignals: []string{"预期信号-" + stepID},
		ProposedAt:      at,
	}
}

func closedWindow(start time.Time, length time.Duration) domain.Window {
	return domain.Window{Start: start, End: start.Add(length)}
}

func buildRun1Events(t *testing.T) []eventstore.Event {
	t.Helper()
	stream := "run:run-1"
	window := 2 * time.Minute
	completed1 := projBase.Add(20 * time.Second)
	completed2 := projBase.Add(40 * time.Second)
	completed3 := projBase.Add(70 * time.Second)
	return []eventstore.Event{
		makeEv(t, "e1", stream, 1, domain.EventRunCreated, runCreatedPayload("run-1", "eng-1", projBase)),
		makeEv(t, "e2", stream, 2, domain.EventStepProposed, proposedPayload("run-1", "s1", domain.ActionHTTPBaseline, "example.com", "核验 HTTP 基线响应", projBase.Add(time.Second))),
		makeEv(t, "e3", stream, 3, domain.EventStepProposed, proposedPayload("run-1", "s2", domain.ActionDNSBaseline, "api.example.com", "核验 DNS 基线解析", projBase.Add(2*time.Second))),
		makeEv(t, "e4", stream, 4, domain.EventStepProposed, proposedPayload("run-1", "s3", domain.ActionTLSBaseline, "tls.example.com", "核验 TLS 基线握手", projBase.Add(3*time.Second))),
		makeEv(t, "e5", stream, 5, domain.EventStepApproved, domain.StepApproved{
			RunID:      "run-1",
			StepID:     "s1",
			ApprovedAt: projBase.Add(10 * time.Second),
			Gate: domain.GateSummary{
				Result:              "approved",
				ApprovedCount:       1,
				MaxSteps:            10,
				ApprovalsLastMinute: 1,
				MaxStepsPerMinute:   5,
				CheckedAt:           projBase.Add(10 * time.Second),
			},
		}),
		makeEv(t, "e6", stream, 6, domain.EventStepCompleted, domain.StepCompleted{
			RunID:       "run-1",
			StepID:      "s1",
			CompletedAt: completed1,
			Receipt:     domain.Receipt{Status: "ok", ElapsedMS: 12, Simulated: true},
		}),
		makeEv(t, "e7", stream, 7, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
			RunID:          "run-1",
			StepID:         "s1",
			AlertIDs:       []string{},
			Classification: domain.ClassificationMissed,
			Window:         closedWindow(completed1, window),
			CorrelatedAt:   projBase.Add(21 * time.Second),
		}),
		makeEv(t, "e8", stream, 8, domain.EventStepApproved, domain.StepApproved{
			RunID:      "run-1",
			StepID:     "s2",
			ApprovedAt: projBase.Add(30 * time.Second),
			Gate:       domain.GateSummary{Result: "approved", ApprovedCount: 2, MaxSteps: 10, ApprovalsLastMinute: 2, MaxStepsPerMinute: 5, CheckedAt: projBase.Add(30 * time.Second)},
		}),
		makeEv(t, "e9", stream, 9, domain.EventStepCompleted, domain.StepCompleted{
			RunID:       "run-1",
			StepID:      "s2",
			CompletedAt: completed2,
			Receipt:     domain.Receipt{Status: "ok", ElapsedMS: 4, Simulated: true},
		}),
		makeEv(t, "e10", stream, 10, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-1",
			AlertID:    "b1",
			StepID:     "s2",
			ObservedAt: projBase.Add(50 * time.Second),
			Source:     "ndr",
			Rule:       "dns-baseline-rule",
			Message:    "观测到与步骤 s2 匹配的 DNS 基线查询",
		}),
		makeEv(t, "e11", stream, 11, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
			RunID:          "run-1",
			StepID:         "s2",
			AlertIDs:       []string{"b1"},
			Classification: domain.ClassificationDetected,
			Window:         closedWindow(completed2, window),
			CorrelatedAt:   projBase.Add(51 * time.Second),
		}),
		makeEv(t, "e12", stream, 12, domain.EventStepApproved, domain.StepApproved{
			RunID:      "run-1",
			StepID:     "s3",
			ApprovedAt: projBase.Add(60 * time.Second),
			Gate:       domain.GateSummary{Result: "approved", ApprovedCount: 3, MaxSteps: 10, ApprovalsLastMinute: 3, MaxStepsPerMinute: 5, CheckedAt: projBase.Add(60 * time.Second)},
		}),
		makeEv(t, "e13", stream, 13, domain.EventStepCompleted, domain.StepCompleted{
			RunID:       "run-1",
			StepID:      "s3",
			CompletedAt: completed3,
			Receipt:     domain.Receipt{Status: "ok", ElapsedMS: 7, Simulated: true},
		}),
		makeEv(t, "e14", stream, 14, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-1",
			AlertID:    "c2",
			StepID:     "s3",
			ObservedAt: projBase.Add(80 * time.Second),
			Source:     "siem",
			Rule:       "tls-baseline-rule",
			Message:    "第二条 TLS 关联警报",
		}),
		makeEv(t, "e15", stream, 15, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-1",
			AlertID:    "c1",
			StepID:     "s3",
			ObservedAt: projBase.Add(90 * time.Second),
			Source:     "siem",
			Rule:       "tls-baseline-rule",
			Message:    "第一条 TLS 关联警报",
		}),
		makeEv(t, "e16", stream, 16, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
			RunID:          "run-1",
			StepID:         "s3",
			AlertIDs:       []string{"c2", "c1"},
			Classification: domain.ClassificationNoisy,
			Window:         closedWindow(completed3, window),
			CorrelatedAt:   projBase.Add(91 * time.Second),
		}),
		makeEv(t, "e17", stream, 17, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-1",
			AlertID:    "bg-1",
			ObservedAt: projBase.Add(100 * time.Second),
			Source:     "siem",
			Rule:       "background-rule",
			Message:    "背景噪声警报",
		}),
		makeEv(t, "e18", stream, 18, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
			RunID:          "run-1",
			StepID:         "s1",
			AlertIDs:       []string{"a1"},
			Classification: domain.ClassificationDetected,
			Window:         closedWindow(completed1, window),
			CorrelatedAt:   projBase.Add(110 * time.Second),
		}),
	}
}

func buildRun2Events(t *testing.T) []eventstore.Event {
	t.Helper()
	stream := "run:run-2"
	completed := projBase.Add(15 * time.Second)
	return []eventstore.Event{
		makeEv(t, "f1", stream, 1, domain.EventRunCreated, runCreatedPayload("run-2", "eng-2", projBase.Add(4*time.Second))),
		makeEv(t, "f2", stream, 2, domain.EventStepProposed, proposedPayload("run-2", "r2s1", domain.ActionHTTPBaseline, "example.com", "第二次运行 HTTP 基线", projBase.Add(5*time.Second))),
		makeEv(t, "f3", stream, 3, domain.EventStepApproved, domain.StepApproved{
			RunID:      "run-2",
			StepID:     "r2s1",
			ApprovedAt: projBase.Add(6 * time.Second),
			Gate:       domain.GateSummary{Result: "approved", ApprovedCount: 1, MaxSteps: 10, ApprovalsLastMinute: 1, MaxStepsPerMinute: 5, CheckedAt: projBase.Add(6 * time.Second)},
		}),
		makeEv(t, "f4", stream, 4, domain.EventStepCompleted, domain.StepCompleted{
			RunID:       "run-2",
			StepID:      "r2s1",
			CompletedAt: completed,
			Receipt:     domain.Receipt{Status: "ok", ElapsedMS: 12, Simulated: true},
		}),
		makeEv(t, "f5", stream, 5, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
			RunID:          "run-2",
			StepID:         "r2s1",
			AlertIDs:       []string{},
			Classification: domain.ClassificationMissed,
			Window:         closedWindow(completed, 2*time.Minute),
			CorrelatedAt:   projBase.Add(16 * time.Second),
		}),
	}
}

func applyAll(t *testing.T, events []eventstore.Event) *Registry {
	t.Helper()
	registry := NewRegistry()
	for _, ev := range events {
		if err := registry.Apply(ev); err != nil {
			t.Fatalf("应用事件 %s 失败：%v", ev.ID, err)
		}
	}
	return registry
}

func TestReplayProducesExpectedViews(t *testing.T) {
	events := append(buildRun1Events(t), buildRun2Events(t)...)
	registry := applyAll(t, events)

	timeline := registry.Timeline("run-1")
	if timeline.RunID != "run-1" || len(timeline.Events) != 18 {
		t.Fatalf("时间线事件数量错误：run_id=%q len=%d", timeline.RunID, len(timeline.Events))
	}
	expectedTimes := []time.Time{
		projBase,
		projBase.Add(time.Second),
		projBase.Add(2 * time.Second),
		projBase.Add(3 * time.Second),
		projBase.Add(10 * time.Second),
		projBase.Add(20 * time.Second),
		projBase.Add(21 * time.Second),
		projBase.Add(30 * time.Second),
		projBase.Add(40 * time.Second),
		projBase.Add(50 * time.Second),
		projBase.Add(51 * time.Second),
		projBase.Add(60 * time.Second),
		projBase.Add(70 * time.Second),
		projBase.Add(80 * time.Second),
		projBase.Add(90 * time.Second),
		projBase.Add(91 * time.Second),
		projBase.Add(100 * time.Second),
		projBase.Add(110 * time.Second),
	}
	for index, item := range timeline.Events {
		if item.Version != int64(index+1) {
			t.Fatalf("时间线第 %d 条版本应为 %d，实际 %d", index, index+1, item.Version)
		}
		if !item.OccurredAt.Equal(expectedTimes[index]) {
			t.Fatalf("时间线第 %d 条 occurred_at 期望 %v，实际 %v", index, expectedTimes[index], item.OccurredAt)
		}
		if item.RunID != "run-1" {
			t.Fatalf("时间线事件 run_id 错误：%q", item.RunID)
		}
		if len(item.Payload) == 0 || !json.Valid(item.Payload) {
			t.Fatalf("时间线事件载荷无效：%s", item.Payload)
		}
	}
	if timeline.Events[0].Type != domain.EventRunCreated || timeline.Events[0].ID != "e1" {
		t.Fatalf("时间线首条事件错误：%+v", timeline.Events[0])
	}

	findings := registry.Findings("run-1")
	if len(findings.Findings) != 1 {
		t.Fatalf("run-1 只应存在 1 条发现，实际 %d：%+v", len(findings.Findings), findings.Findings)
	}
	finding := findings.Findings[0]
	expectedWindow := closedWindow(projBase.Add(70*time.Second), 2*time.Minute)
	if finding.RunID != "run-1" || finding.StepID != "s3" || finding.Classification != domain.ClassificationNoisy {
		t.Fatalf("发现标识或分类错误：%+v", finding)
	}
	if finding.Action != domain.ActionTLSBaseline || finding.Target != "tls.example.com" || finding.Rationale != "核验 TLS 基线握手" {
		t.Fatalf("发现步骤元数据错误：%+v", finding)
	}
	if !reflect.DeepEqual(finding.AlertIDs, []string{"c1", "c2"}) {
		t.Fatalf("发现警报应排序：%v", finding.AlertIDs)
	}
	if !finding.Window.Start.Equal(expectedWindow.Start) || !finding.Window.End.Equal(expectedWindow.End) {
		t.Fatalf("发现关联窗口错误：%+v", finding.Window)
	}
	if !finding.CorrelatedAt.Equal(projBase.Add(91 * time.Second)) {
		t.Fatalf("发现关联时间错误：%v", finding.CorrelatedAt)
	}
	if finding.NoteZh != "命中多条关联警报（告警噪声）" {
		t.Fatalf("噪声发现中文说明错误：%q", finding.NoteZh)
	}

	coverage := registry.Coverage("run-1")
	if len(coverage.Runs) != 1 {
		t.Fatalf("单运行覆盖应返回 1 行，实际 %d", len(coverage.Runs))
	}
	row := coverage.Runs[0]
	if row.RunID != "run-1" || row.Detected != 2 || row.Missed != 0 || row.Noisy != 1 || row.Total != 3 || row.BackgroundAlerts != 1 {
		t.Fatalf("run-1 覆盖统计错误：%+v", row)
	}
	if coverage.Overall != (CoverageCounts{Detected: 2, Missed: 0, Noisy: 1, Total: 3, BackgroundAlerts: 1}) {
		t.Fatalf("run-1 单独查询的总体统计应等于该运行：%+v", coverage.Overall)
	}

	allFindings := registry.Findings("")
	if len(allFindings.Findings) != 2 {
		t.Fatalf("全部发现应为 2 条，实际 %d：%+v", len(allFindings.Findings), allFindings.Findings)
	}
	if allFindings.Findings[0].RunID != "run-1" || allFindings.Findings[0].StepID != "s3" {
		t.Fatalf("全部发现排序第一条错误：%+v", allFindings.Findings[0])
	}
	if allFindings.Findings[1].RunID != "run-2" || allFindings.Findings[1].StepID != "r2s1" || allFindings.Findings[1].Classification != domain.ClassificationMissed {
		t.Fatalf("全部发现第二条错误：%+v", allFindings.Findings[1])
	}
	if !reflect.DeepEqual(allFindings.Findings[1].AlertIDs, []string{}) {
		t.Fatalf("漏检发现的警报列表应为空数组：%#v", allFindings.Findings[1].AlertIDs)
	}
	if allFindings.Findings[1].NoteZh != "未检测到关联警报（检测缺口）" {
		t.Fatalf("漏检发现中文说明错误：%q", allFindings.Findings[1].NoteZh)
	}

	allCoverage := registry.Coverage("")
	if len(allCoverage.Runs) != 2 {
		t.Fatalf("全部覆盖应返回 2 行，实际 %d", len(allCoverage.Runs))
	}
	if allCoverage.Runs[0].RunID != "run-1" || allCoverage.Runs[1].RunID != "run-2" {
		t.Fatalf("覆盖行未按运行标识排序：%+v", allCoverage.Runs)
	}
	if allCoverage.Runs[1].Missed != 1 || allCoverage.Runs[1].Detected != 0 || allCoverage.Runs[1].Noisy != 0 || allCoverage.Runs[1].Total != 1 {
		t.Fatalf("run-2 覆盖统计错误：%+v", allCoverage.Runs[1])
	}
	if allCoverage.Overall != (CoverageCounts{Detected: 2, Missed: 1, Noisy: 1, Total: 4, BackgroundAlerts: 1}) {
		t.Fatalf("全部覆盖总体统计错误：%+v", allCoverage.Overall)
	}

	allTimeline := registry.Timeline("")
	expectedAllTimes := append(append([]eventstore.Event{}, buildRun1Events(t)...), buildRun2Events(t)...)
	if len(allTimeline.Events) != len(expectedAllTimes) {
		t.Fatalf("全部时间线事件数量错误：%d", len(allTimeline.Events))
	}
	if allTimeline.Events[0].RunID != "run-1" || allTimeline.Events[18].RunID != "run-2" {
		t.Fatalf("全部时间线应按运行标识分组排序：首=%s 末=%s", allTimeline.Events[0].RunID, allTimeline.Events[18].RunID)
	}

	emptyTimeline := registry.Timeline("run-missing")
	if emptyTimeline.RunID != "run-missing" || emptyTimeline.Events == nil || len(emptyTimeline.Events) != 0 {
		t.Fatalf("未知运行时间线应为空数组：%+v", emptyTimeline)
	}
	emptyFindings := registry.Findings("run-missing")
	if emptyFindings.Findings == nil || len(emptyFindings.Findings) != 0 {
		t.Fatalf("未知运行发现应为空数组：%+v", emptyFindings)
	}
	emptyCoverage := registry.Coverage("run-missing")
	if len(emptyCoverage.Runs) != 1 || emptyCoverage.Runs[0].RunID != "run-missing" || emptyCoverage.Runs[0].Total != 0 {
		t.Fatalf("指定未知运行应保留零值行：%+v", emptyCoverage)
	}
	emptyOverall := NewRegistry().Coverage("")
	if emptyOverall.Runs == nil || len(emptyOverall.Runs) != 0 || emptyOverall.Overall != (CoverageCounts{}) {
		t.Fatalf("空注册表的全部覆盖应返回空数组：%+v", emptyOverall)
	}
}

func TestReplayDeterministicAcrossRegistries(t *testing.T) {
	events := append(buildRun1Events(t), buildRun2Events(t)...)
	first := applyAll(t, events)
	second := applyAll(t, events)
	other := applyAll(t, append([]eventstore.Event{}, events...))
	other.Findings("run-1")
	other.Coverage("")
	if !reflect.DeepEqual(first.Timeline(""), second.Timeline("")) {
		t.Fatal("两次重放的时间线不一致")
	}
	if !reflect.DeepEqual(first.Findings(""), other.Findings("")) {
		t.Fatal("两次重放的发现不一致")
	}
	if !reflect.DeepEqual(first.Coverage(""), other.Coverage("")) {
		t.Fatal("两次重放的覆盖不一致")
	}
}

func TestDuplicateDeliveryIsIdempotent(t *testing.T) {
	events := append(buildRun1Events(t), buildRun2Events(t)...)
	registry := applyAll(t, events)
	baselineTimeline := registry.Timeline("")
	baselineFindings := registry.Findings("")
	baselineCoverage := registry.Coverage("")
	for pass := 0; pass < 3; pass++ {
		for _, ev := range events {
			if err := registry.Apply(ev); err != nil {
				t.Fatalf("重复应用事件 %s 失败：%v", ev.ID, err)
			}
		}
	}
	if !reflect.DeepEqual(registry.Timeline(""), baselineTimeline) {
		t.Fatal("重复投递改变了时间线")
	}
	if !reflect.DeepEqual(registry.Findings(""), baselineFindings) {
		t.Fatal("重复投递改变了发现")
	}
	if !reflect.DeepEqual(registry.Coverage(""), baselineCoverage) {
		t.Fatal("重复投递改变了覆盖")
	}

	scopeEvent := makeEv(t, "eng-1", "engagement:eng-1", 1, domain.EventEngagementScopeVerified, domain.EngagementScopeVerified{EngagementID: "eng-1"})
	if err := registry.Apply(scopeEvent); err != nil {
		t.Fatalf("授权范围事件应被忽略而非报错：%v", err)
	}
	if err := registry.Apply(scopeEvent); err != nil {
		t.Fatalf("重复授权范围事件应被忽略：%v", err)
	}
	if !reflect.DeepEqual(registry.Timeline(""), baselineTimeline) {
		t.Fatal("授权范围事件不应进入运行时间线")
	}
}

func TestClassificationUpdatesLatestWins(t *testing.T) {
	stream := "run:run-3"
	completed := projBase.Add(30 * time.Second)
	window := 2 * time.Minute
	events := []eventstore.Event{
		makeEv(t, "u1", stream, 1, domain.EventRunCreated, runCreatedPayload("run-3", "eng-3", projBase)),
		makeEv(t, "u2", stream, 2, domain.EventStepProposed, proposedPayload("run-3", "s1", domain.ActionTLSBaseline, "example.com", "三级状态切换验证", projBase.Add(time.Second))),
		makeEv(t, "u3", stream, 3, domain.EventStepApproved, domain.StepApproved{
			RunID:      "run-3",
			StepID:     "s1",
			ApprovedAt: projBase.Add(2 * time.Second),
			Gate:       domain.GateSummary{Result: "approved", ApprovedCount: 1, MaxSteps: 10, ApprovalsLastMinute: 1, MaxStepsPerMinute: 5, CheckedAt: projBase.Add(2 * time.Second)},
		}),
		makeEv(t, "u4", stream, 4, domain.EventStepCompleted, domain.StepCompleted{
			RunID:       "run-3",
			StepID:      "s1",
			CompletedAt: completed,
			Receipt:     domain.Receipt{Status: "ok", ElapsedMS: 7, Simulated: true},
		}),
		makeEv(t, "u5", stream, 5, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
			RunID:          "run-3",
			StepID:         "s1",
			AlertIDs:       []string{"b", "a"},
			Classification: domain.ClassificationNoisy,
			Window:         closedWindow(completed, window),
			CorrelatedAt:   projBase.Add(31 * time.Second),
		}),
	}
	registry := applyAll(t, events)

	findings := registry.Findings("run-3").Findings
	if len(findings) != 1 || findings[0].Classification != domain.ClassificationNoisy {
		t.Fatalf("噪声分类应暴露为发现：%+v", findings)
	}
	if !reflect.DeepEqual(findings[0].AlertIDs, []string{"a", "b"}) {
		t.Fatalf("警报排序错误：%v", findings[0].AlertIDs)
	}
	coverage := registry.Coverage("run-3")
	if coverage.Runs[0].Noisy != 1 || coverage.Runs[0].Detected != 0 || coverage.Runs[0].Missed != 0 || coverage.Runs[0].Total != 1 {
		t.Fatalf("噪声覆盖计数错误：%+v", coverage.Runs[0])
	}

	detected := makeEv(t, "u6", stream, 6, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
		RunID:          "run-3",
		StepID:         "s1",
		AlertIDs:       []string{"only"},
		Classification: domain.ClassificationDetected,
		Window:         closedWindow(completed, window),
		CorrelatedAt:   projBase.Add(32 * time.Second),
	})
	if err := registry.Apply(detected); err != nil {
		t.Fatalf("应用 detected 事件失败：%v", err)
	}
	if got := registry.Findings("run-3").Findings; len(got) != 0 {
		t.Fatalf("步骤被重新分类为已检出后应移除发现：%+v", got)
	}
	coverage = registry.Coverage("run-3")
	if coverage.Runs[0].Noisy != 0 || coverage.Runs[0].Detected != 1 || coverage.Runs[0].Missed != 0 || coverage.Runs[0].Total != 1 {
		t.Fatalf("重新分类为已检出后覆盖计数错误：%+v", coverage.Runs[0])
	}

	missed := makeEv(t, "u7", stream, 7, domain.EventTelemetryCorrelated, domain.TelemetryCorrelated{
		RunID:          "run-3",
		StepID:         "s1",
		AlertIDs:       nil,
		Classification: domain.ClassificationMissed,
		Window:         closedWindow(completed, window),
		CorrelatedAt:   projBase.Add(33 * time.Second),
	})
	if err := registry.Apply(missed); err != nil {
		t.Fatalf("应用 missed 事件失败：%v", err)
	}
	findings = registry.Findings("run-3").Findings
	if len(findings) != 1 || findings[0].Classification != domain.ClassificationMissed {
		t.Fatalf("重新分类为漏检后应重新出现发现：%+v", findings)
	}
	if findings[0].AlertIDs == nil || len(findings[0].AlertIDs) != 0 {
		t.Fatalf("漏检发现警报列表应为空数组：%#v", findings[0].AlertIDs)
	}
	if !findings[0].CorrelatedAt.Equal(projBase.Add(33 * time.Second)) {
		t.Fatalf("发现时间未更新：%v", findings[0].CorrelatedAt)
	}
	coverage = registry.Coverage("run-3")
	if coverage.Runs[0].Detected != 0 || coverage.Runs[0].Missed != 1 || coverage.Runs[0].Noisy != 0 || coverage.Runs[0].Total != 1 {
		t.Fatalf("重新分类为漏检后覆盖计数错误：%+v", coverage.Runs[0])
	}

	for pass := 0; pass < 2; pass++ {
		if err := registry.Apply(missed); err != nil {
			t.Fatalf("重复应用 missed 事件失败：%v", err)
		}
		if err := registry.Apply(detected); err != nil {
			t.Fatalf("重复应用旧 detected 事件失败：%v", err)
		}
	}
	if got := registry.Findings("run-3").Findings; len(got) != 1 || got[0].Classification != domain.ClassificationMissed {
		t.Fatalf("已投递事件重复投递不应回滚分类：%+v", got)
	}
	if len(registry.Timeline("run-3").Events) != 7 {
		t.Fatalf("重复事件不应追加到时间线：%d", len(registry.Timeline("run-3").Events))
	}
}

func TestBackgroundAlertsAreDeduplicatedAndCountedSeparately(t *testing.T) {
	stream := "run:run-4"
	events := []eventstore.Event{
		makeEv(t, "bg-ev-1", stream, 1, domain.EventRunCreated, runCreatedPayload("run-4", "eng-4", projBase)),
		makeEv(t, "bg-ev-2", stream, 2, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-4",
			AlertID:    "bg-same",
			ObservedAt: projBase.Add(time.Minute),
			Source:     "siem",
			Rule:       "background-rule",
			Message:    "第一次背景警报",
		}),
		makeEv(t, "bg-ev-3", stream, 3, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-4",
			AlertID:    "bg-same",
			ObservedAt: projBase.Add(2 * time.Minute),
			Source:     "siem",
			Rule:       "background-rule",
			Message:    "同一警报的第二次上报",
		}),
		makeEv(t, "bg-ev-4", stream, 4, domain.EventTelemetryImported, domain.TelemetryImported{
			RunID:      "run-4",
			AlertID:    "bg-other",
			ObservedAt: projBase.Add(3 * time.Minute),
			Source:     "siem",
			Rule:       "background-rule",
			Message:    "另一条背景警报",
		}),
	}
	registry := applyAll(t, events)
	coverage := registry.Coverage("run-4")
	if coverage.Runs[0].BackgroundAlerts != 2 {
		t.Fatalf("背景警报应按警报标识去重，期望 2，实际 %d", coverage.Runs[0].BackgroundAlerts)
	}
	if coverage.Runs[0].Total != 0 || len(registry.Findings("run-4").Findings) != 0 {
		t.Fatalf("背景警报不应计入三类分类：%+v", coverage.Runs[0])
	}
	if len(registry.Timeline("run-4").Events) != 4 {
		t.Fatalf("时间线应保留原始 4 条事件：%d", len(registry.Timeline("run-4").Events))
	}
}

func TestApplyErrorsTable(t *testing.T) {
	cases := []struct {
		name        string
		event       eventstore.Event
		errContains string
	}{
		{name: "缺少事件标识", event: rawEv("", "run:r", 1, domain.EventRunCreated, `{}`), errContains: "缺少唯一标识"},
		{name: "未知事件类型", event: rawEv("bad1", "run:r", 1, "unknown.event", `{}`), errContains: "未知事件类型"},
		{name: "非运行事件流", event: rawEv("bad2", "engagement:eng-1", 1, domain.EventRunCreated, `{}`), errContains: "非法的运行事件流"},
		{name: "空运行事件流", event: rawEv("bad3", "run:", 1, domain.EventRunCreated, `{}`), errContains: "非法的运行事件流"},
		{name: "运行创建时间字段无效", event: rawEv("bad4", "run:r", 1, domain.EventRunCreated, `{"created_at":"not-a-time"}`), errContains: "解析事件 run.created 时间字段失败"},
		{name: "步骤提案载荷非法", event: rawEv("bad5", "run:r", 1, domain.EventStepProposed, `{"proposed_at":`), errContains: "解析事件 step.proposed 载荷失败"},
		{name: "步骤提案运行标识不一致", event: rawEv("bad6", "run:r", 1, domain.EventStepProposed, `{"run_id":"other","step_id":"s1","proposed_at":"2026-05-01T10:00:00Z"}`), errContains: "步骤事件运行标识与事件流不一致"},
		{name: "步骤批准载荷非法", event: rawEv("bad7", "run:r", 1, domain.EventStepApproved, `{"approved_at":`), errContains: "解析事件 step.approved 载荷失败"},
		{name: "步骤拒绝载荷非法", event: rawEv("bad8", "run:r", 1, domain.EventStepRejected, `{"rejected_at":`), errContains: "解析事件 step.rejected 载荷失败"},
		{name: "步骤完成载荷非法", event: rawEv("bad9", "run:r", 1, domain.EventStepCompleted, `{"completed_at":`), errContains: "解析事件 step.completed 载荷失败"},
		{name: "遥测导入载荷非法", event: rawEv("bad10", "run:r", 1, domain.EventTelemetryImported, `{"observed_at":`), errContains: "解析事件 telemetry.imported 载荷失败"},
		{name: "遥测关联载荷非法", event: rawEv("bad11", "run:r", 1, domain.EventTelemetryCorrelated, `{"correlated_at":`), errContains: "解析事件 telemetry.correlated 载荷失败"},
		{name: "遥测关联运行标识不一致", event: rawEv("bad12", "run:r", 1, domain.EventTelemetryCorrelated, `{"run_id":"other","step_id":"s1","correlated_at":"2026-05-01T10:00:00Z"}`), errContains: "关联事件运行标识与事件流不一致"},
		{name: "运行终止载荷非法", event: rawEv("bad13", "run:r", 1, domain.EventRunStopped, `{"stopped_at":`), errContains: "解析事件 run.stopped 载荷失败"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			registry := NewRegistry()
			err := registry.Apply(tc.event)
			if err == nil {
				t.Fatalf("期望错误包含 %q，实际应用成功", tc.errContains)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
			}
			if len(registry.Timeline("").Events) != 0 {
				t.Fatal("失败事件不应写入投影")
			}
		})
	}
}

func TestPayloadsAreIsolatedFromOutsideMutation(t *testing.T) {
	events := buildRun1Events(t)[:1]
	registry := applyAll(t, events)
	original := append(json.RawMessage(nil), events[0].Payload...)
	events[0].Payload[0] = '['
	timeline := registry.Timeline("run-1")
	if !reflect.DeepEqual(timeline.Events[0].Payload, original) {
		t.Fatalf("外部修改源事件载荷影响了投影：%s", timeline.Events[0].Payload)
	}
	timeline.Events[0].Payload[0] = '['
	again := registry.Timeline("run-1")
	if !reflect.DeepEqual(again.Events[0].Payload, original) {
		t.Fatalf("外部修改投影返回值影响了内部状态：%s", again.Events[0].Payload)
	}

	allEvents := buildRun1Events(t)
	full := applyAll(t, allEvents)
	findingView := full.Findings("run-1")
	before := append([]string(nil), findingView.Findings[0].AlertIDs...)
	findingView.Findings[0].AlertIDs[0] = "tampered"
	after := full.Findings("run-1")
	if !reflect.DeepEqual(after.Findings[0].AlertIDs, before) {
		t.Fatalf("外部修改发现警报列表影响了内部状态：%v", after.Findings[0].AlertIDs)
	}
}

func TestFailedApplyDoesNotMarkEventSeen(t *testing.T) {
	registry := NewRegistry()
	bad := rawEv("retry-1", "run:r", 1, domain.EventStepProposed, `{"run_id":"other","proposed_at":"2026-05-01T10:00:00Z"}`)
	if err := registry.Apply(bad); err == nil {
		t.Fatal("非法事件应失败")
	}
	fixed := makeEv(t, "retry-1", "run:r", 1, domain.EventStepProposed, proposedPayload("r", "s1", domain.ActionHTTPBaseline, "example.com", "修复后重新投递", projBase))
	if err := registry.Apply(fixed); err != nil {
		t.Fatalf("修正后同一标识事件应可应用：%v", err)
	}
	if len(registry.Timeline("r").Events) != 1 {
		t.Fatalf("修正后时间线应有 1 条事件：%d", len(registry.Timeline("r").Events))
	}
}
