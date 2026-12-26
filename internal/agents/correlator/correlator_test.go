package correlator

import (
	"reflect"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/domain"
)

var corrCompleted = time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

type alertSpec struct {
	id     string
	stepID string
	offset time.Duration
	zone   *time.Location
}

func corrRun(completedAt time.Time, status string) *domain.Run {
	run := domain.NewRun()
	run.ID = "run-1"
	run.Steps["step-1"] = &domain.Step{
		StepID:      "step-1",
		Action:      domain.ActionHTTPBaseline,
		Target:      "example.com",
		Status:      status,
		CompletedAt: completedAt,
	}
	return run
}

func attachAlerts(run *domain.Run, specs []alertSpec) {
	for index, spec := range specs {
		observed := corrCompleted.Add(spec.offset)
		if spec.zone != nil {
			observed = observed.In(spec.zone)
		}
		alert := domain.TelemetryAlert{
			AlertID:    spec.id,
			StepID:     spec.stepID,
			ObservedAt: observed,
			Source:     "siem",
			Rule:       "rule-" + string(rune('a'+index)),
			Message:    "测试警报",
		}
		run.Alerts[spec.id] = alert
		run.AlertOrder = append(run.AlertOrder, spec.id)
	}
}

func TestAnalyzeClassificationTable(t *testing.T) {
	eastEight := time.FixedZone("东八区", 8*3600)
	cases := []struct {
		name           string
		window         time.Duration
		alerts         []alertSpec
		wantClass      string
		wantIDs        []string
		wantWindowSize time.Duration
	}{
		{
			name:           "无警报归为漏检",
			window:         2 * time.Minute,
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "恰好一条警报归为已检出",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 30 * time.Second}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "闭区间起点计入",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 0}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "闭区间终点计入",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 2 * time.Minute}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "起点前一纳秒排除",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: -time.Nanosecond}},
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "终点后一纳秒排除",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 2*time.Minute + time.Nanosecond}},
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "两条警报归为告警噪声并排序",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "z2", stepID: "step-1", offset: 10 * time.Second}, {id: "a1", stepID: "step-1", offset: 20 * time.Second}},
			wantClass:      domain.ClassificationNoisy,
			wantIDs:        []string{"a1", "z2"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "三条警报归为告警噪声并排序",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "m3", stepID: "step-1", offset: 1 * time.Second}, {id: "a1", stepID: "step-1", offset: 2 * time.Second}, {id: "k2", stepID: "step-1", offset: 3 * time.Second}},
			wantClass:      domain.ClassificationNoisy,
			wantIDs:        []string{"a1", "k2", "m3"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "其他步骤警报被忽略",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "other-1", stepID: "step-2", offset: 10 * time.Second}, {id: "other-2", stepID: "step-2", offset: 20 * time.Second}},
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "空步骤标识警报被忽略",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "bg-1", stepID: "", offset: 10 * time.Second}},
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "混入其他步骤后恰好一条匹配仍为已检出",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "other-1", stepID: "step-2", offset: 10 * time.Second}, {id: "bg-1", stepID: "", offset: 15 * time.Second}, {id: "hit-1", stepID: "step-1", offset: 40 * time.Second}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"hit-1"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "匹配与不匹配混合噪声只统计匹配项",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "other-1", stepID: "step-2", offset: 10 * time.Second}, {id: "b2", stepID: "step-1", offset: 15 * time.Second}, {id: "a1", stepID: "step-1", offset: 40 * time.Second}},
			wantClass:      domain.ClassificationNoisy,
			wantIDs:        []string{"a1", "b2"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "非UTC时区的等价终点时刻计入",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 2 * time.Minute, zone: eastEight}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "非UTC时区提前一纳秒计入",
			window:         2 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 2*time.Minute - time.Nanosecond, zone: eastEight}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 2 * time.Minute,
		},
		{
			name:           "零窗口同一时刻计入",
			window:         0,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 0}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 0,
		},
		{
			name:           "零窗口稍后一纳秒排除",
			window:         0,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: time.Nanosecond}},
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 0,
		},
		{
			name:           "负窗口按零处理同一时刻计入",
			window:         -5 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: 0}},
			wantClass:      domain.ClassificationDetected,
			wantIDs:        []string{"a1"},
			wantWindowSize: 0,
		},
		{
			name:           "负窗口按零处理稍后排除",
			window:         -5 * time.Minute,
			alerts:         []alertSpec{{id: "a1", stepID: "step-1", offset: time.Second}},
			wantClass:      domain.ClassificationMissed,
			wantIDs:        []string{},
			wantWindowSize: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			run := corrRun(corrCompleted, domain.StepStatusCompleted)
			attachAlerts(run, tc.alerts)
			result, ok := Analyze(run, "step-1", tc.window)
			if !ok {
				t.Fatal("已完成步骤应返回可关联结果")
			}
			if result.Classification != tc.wantClass {
				t.Fatalf("分类期望 %q，实际 %q", tc.wantClass, result.Classification)
			}
			if result.AlertIDs == nil {
				t.Fatal("警报列表不应为 nil")
			}
			if !reflect.DeepEqual(result.AlertIDs, tc.wantIDs) {
				t.Fatalf("警报列表期望 %v，实际 %v", tc.wantIDs, result.AlertIDs)
			}
			if !result.Window.Start.Equal(corrCompleted) || result.Window.Start.Location() != time.UTC {
				t.Fatalf("窗口起点应为 UTC 完成时间：%v", result.Window.Start)
			}
			wantEnd := corrCompleted.Add(tc.wantWindowSize)
			if !result.Window.End.Equal(wantEnd) || result.Window.End.Location() != time.UTC {
				t.Fatalf("窗口终点期望 %v，实际 %v", wantEnd, result.Window.End)
			}
		})
	}
}

func TestAnalyzeCompletedAtNormalizedToUTC(t *testing.T) {
	eastEight := time.FixedZone("东八区", 8*3600)
	local := corrCompleted.In(eastEight)
	run := corrRun(local, domain.StepStatusCompleted)
	result, ok := Analyze(run, "step-1", 2*time.Minute)
	if !ok {
		t.Fatal("应返回可关联结果")
	}
	if result.Window.Start.Location() != time.UTC || result.Window.End.Location() != time.UTC {
		t.Fatalf("窗口边界应转换为 UTC：%v %v", result.Window.Start, result.Window.End)
	}
	if !result.Window.Start.Equal(corrCompleted) || !result.Window.End.Equal(corrCompleted.Add(2*time.Minute)) {
		t.Fatalf("窗口时刻错误：%+v", result.Window)
	}
}

func TestAnalyzeReturnsFalseTable(t *testing.T) {
	completed := corrRun(corrCompleted, domain.StepStatusCompleted)
	cases := []struct {
		name   string
		build  func() *domain.Run
		stepID string
	}{
		{name: "运行为空", build: func() *domain.Run { return nil }, stepID: "step-1"},
		{name: "步骤不存在", build: func() *domain.Run { return completed }, stepID: "missing"},
		{name: "步骤空标识", build: func() *domain.Run { return completed }, stepID: ""},
		{name: "步骤刚提出", build: func() *domain.Run { return corrRun(time.Time{}, domain.StepStatusProposed) }, stepID: "step-1"},
		{name: "步骤已批准未完成", build: func() *domain.Run { return corrRun(time.Time{}, domain.StepStatusApproved) }, stepID: "step-1"},
		{name: "步骤已拒绝", build: func() *domain.Run { return corrRun(time.Time{}, domain.StepStatusRejected) }, stepID: "step-1"},
		{name: "完成时间缺失", build: func() *domain.Run { return corrRun(time.Time{}, domain.StepStatusCompleted) }, stepID: "step-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, ok := Analyze(tc.build(), tc.stepID, 2*time.Minute)
			if ok {
				t.Fatalf("不应返回可关联结果：%+v", result)
			}
			if !reflect.DeepEqual(result, Result{}) {
				t.Fatalf("失败时结果应为零值：%+v", result)
			}
		})
	}
}

func TestAnalyzeDoesNotDependOnInputOrder(t *testing.T) {
	first := corrRun(corrCompleted, domain.StepStatusCompleted)
	attachAlerts(first, []alertSpec{{id: "b", stepID: "step-1", offset: time.Second}, {id: "a", stepID: "step-1", offset: 2 * time.Second}})
	second := corrRun(corrCompleted, domain.StepStatusCompleted)
	attachAlerts(second, []alertSpec{{id: "a", stepID: "step-1", offset: 3 * time.Second}, {id: "b", stepID: "step-1", offset: 4 * time.Second}})
	firstResult, ok := Analyze(first, "step-1", time.Minute)
	if !ok {
		t.Fatal("第一次分析应成功")
	}
	secondResult, ok := Analyze(second, "step-1", time.Minute)
	if !ok {
		t.Fatal("第二次分析应成功")
	}
	if !SameAsCurrent(&domain.Correlation{
		AlertIDs:       firstResult.AlertIDs,
		Classification: firstResult.Classification,
		Window:         firstResult.Window,
	}, secondResult) {
		t.Fatalf("警报到达顺序不应影响分类结果：%+v vs %+v", firstResult, secondResult)
	}
}

func TestSameAsCurrentTable(t *testing.T) {
	result := Result{
		Classification: domain.ClassificationNoisy,
		AlertIDs:       []string{"a", "b"},
		Window:         domain.Window{Start: corrCompleted, End: corrCompleted.Add(time.Minute)},
	}
	cases := []struct {
		name    string
		current *domain.Correlation
		result  Result
		want    bool
	}{
		{name: "当前为空", current: nil, result: result, want: false},
		{name: "完全一致", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a", "b"}, Window: result.Window}, result: result, want: true},
		{name: "当前警报顺序不同视为一致", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"b", "a"}, Window: result.Window}, result: result, want: true},
		{name: "分类不同", current: &domain.Correlation{Classification: domain.ClassificationMissed, AlertIDs: []string{"a", "b"}, Window: result.Window}, result: result, want: false},
		{name: "警报数量不同", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a"}, Window: result.Window}, result: result, want: false},
		{name: "警报内容不同", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a", "c"}, Window: result.Window}, result: result, want: false},
		{name: "窗口起点不同", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a", "b"}, Window: domain.Window{Start: corrCompleted.Add(time.Nanosecond), End: result.Window.End}}, result: result, want: false},
		{name: "窗口终点不同", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a", "b"}, Window: domain.Window{Start: result.Window.Start, End: result.Window.End.Add(time.Nanosecond)}}, result: result, want: false},
		{name: "窗口非UTC等价时刻视为一致", current: &domain.Correlation{Classification: domain.ClassificationNoisy, AlertIDs: []string{"a", "b"}, Window: domain.Window{Start: result.Window.Start.In(time.FixedZone("东八区", 8*3600)), End: result.Window.End.In(time.FixedZone("西五区", -5*3600))}}, result: result, want: true},
		{name: "空警报列表一致", current: &domain.Correlation{Classification: domain.ClassificationMissed, AlertIDs: nil, Window: result.Window}, result: Result{Classification: domain.ClassificationMissed, AlertIDs: []string{}, Window: result.Window}, want: true},
		{name: "空与非空不一致", current: &domain.Correlation{Classification: domain.ClassificationMissed, AlertIDs: nil, Window: result.Window}, result: Result{Classification: domain.ClassificationMissed, AlertIDs: []string{"a"}, Window: result.Window}, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			before := []string(nil)
			if tc.current != nil {
				before = append([]string(nil), tc.current.AlertIDs...)
			}
			if got := SameAsCurrent(tc.current, tc.result); got != tc.want {
				t.Fatalf("SameAsCurrent 期望 %v，实际 %v", tc.want, got)
			}
			if tc.current != nil && !reflect.DeepEqual(tc.current.AlertIDs, before) {
				t.Fatalf("SameAsCurrent 不应修改当前关联警报顺序：%v -> %v", before, tc.current.AlertIDs)
			}
		})
	}
}
