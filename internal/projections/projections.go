package projections

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"nezha_cyber_offsec/internal/domain"
	"nezha_cyber_offsec/internal/eventstore"
)

type TimelineEvent struct {
	ID         string          `json:"id"`
	RunID      string          `json:"run_id"`
	Version    int64           `json:"version"`
	Type       string          `json:"type"`
	OccurredAt time.Time       `json:"occurred_at"`
	Payload    json.RawMessage `json:"payload"`
}

type TimelineView struct {
	RunID  string          `json:"run_id"`
	Events []TimelineEvent `json:"events"`
}

type Finding struct {
	RunID          string        `json:"run_id"`
	StepID         string        `json:"step_id"`
	Action         string        `json:"action"`
	Target         string        `json:"target"`
	Rationale      string        `json:"rationale"`
	Classification string        `json:"classification"`
	AlertIDs       []string      `json:"alert_ids"`
	Window         domain.Window `json:"window"`
	CorrelatedAt   time.Time     `json:"correlated_at"`
	NoteZh         string        `json:"note_zh"`
}

type FindingsView struct {
	RunID    string    `json:"run_id"`
	Findings []Finding `json:"findings"`
}

type CoverageCounts struct {
	Detected         int `json:"detected"`
	Missed           int `json:"missed"`
	Noisy            int `json:"noisy"`
	Total            int `json:"total"`
	BackgroundAlerts int `json:"background_alerts"`
}

type RunCoverage struct {
	RunID            string `json:"run_id"`
	Detected         int    `json:"detected"`
	Missed           int    `json:"missed"`
	Noisy            int    `json:"noisy"`
	Total            int    `json:"total"`
	BackgroundAlerts int    `json:"background_alerts"`
}

type CoverageView struct {
	Overall CoverageCounts `json:"overall"`
	Runs    []RunCoverage  `json:"runs"`
}

type stepMeta struct {
	action    string
	target    string
	rationale string
}

type Registry struct {
	mu              sync.RWMutex
	seen            map[string]struct{}
	timelines       map[string][]TimelineEvent
	metas           map[string]map[string]stepMeta
	findings        map[string]map[string]Finding
	classifications map[string]map[string]string
	background      map[string]map[string]struct{}
}

func NewRegistry() *Registry {
	return &Registry{
		seen:            make(map[string]struct{}),
		timelines:       make(map[string][]TimelineEvent),
		metas:           make(map[string]map[string]stepMeta),
		findings:        make(map[string]map[string]Finding),
		classifications: make(map[string]map[string]string),
		background:      make(map[string]map[string]struct{}),
	}
}

func runIDFromStream(streamID string) (string, bool) {
	if !strings.HasPrefix(streamID, domain.StreamRunPrefix) {
		return "", false
	}
	runID := strings.TrimPrefix(streamID, domain.StreamRunPrefix)
	if runID == "" {
		return "", false
	}
	return runID, true
}

func occurredAt(ev eventstore.Event) (time.Time, error) {
	parse := func(payload any) (time.Time, error) {
		if err := json.Unmarshal(ev.Payload, payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 时间字段失败：%w", ev.Type, err)
		}
		return extractTime(payload), nil
	}
	switch ev.Type {
	case domain.EventRunCreated:
		var payload domain.RunCreated
		t, err := parse(&payload)
		return t, err
	case domain.EventStepProposed:
		var payload domain.StepProposed
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.ProposedAt.UTC(), nil
	case domain.EventStepApproved:
		var payload domain.StepApproved
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.ApprovedAt.UTC(), nil
	case domain.EventStepRejected:
		var payload domain.StepRejected
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.RejectedAt.UTC(), nil
	case domain.EventStepCompleted:
		var payload domain.StepCompleted
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.CompletedAt.UTC(), nil
	case domain.EventStepExecuting:
		var payload domain.StepExecuting
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.StartedAt.UTC(), nil
	case domain.EventStepOutput:
		var payload domain.StepOutput
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.At.UTC(), nil
	case domain.EventToolboxInventoried:
		var payload domain.ToolboxInventoried
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.CheckedAt.UTC(), nil
	case domain.EventToolboxProvisioning:
		var payload domain.ToolboxProvisioning
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.StartedAt.UTC(), nil
	case domain.EventToolboxProvisioned:
		var payload domain.ToolboxProvisioned
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.ProvisionedAt.UTC(), nil
	case domain.EventToolboxCleaned:
		var payload domain.ToolboxCleaned
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.RemovedAt.UTC(), nil
	case domain.EventPlannerFailed:
		var payload domain.PlannerFailed
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.At.UTC(), nil
	case domain.EventTelemetryImported:
		var payload domain.TelemetryImported
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.ObservedAt.UTC(), nil
	case domain.EventTelemetryCorrelated:
		var payload domain.TelemetryCorrelated
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.CorrelatedAt.UTC(), nil
	case domain.EventRunStopped:
		var payload domain.RunStopped
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return time.Time{}, fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		return payload.StoppedAt.UTC(), nil
	default:
		return time.Time{}, fmt.Errorf("未知事件类型：%s", ev.Type)
	}
}

func extractTime(payload any) time.Time {
	if created, ok := payload.(*domain.RunCreated); ok {
		return created.CreatedAt.UTC()
	}
	return time.Time{}
}

func (r *Registry) Apply(ev eventstore.Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ev.ID == "" {
		return fmt.Errorf("事件缺少唯一标识")
	}
	if _, exists := r.seen[ev.ID]; exists {
		return nil
	}
	if ev.Type == domain.EventEngagementScopeVerified {
		r.seen[ev.ID] = struct{}{}
		return nil
	}
	if strings.HasPrefix(ev.StreamID, domain.StreamSystemPrefix) {
		// 系统流（全局 Kill switch 等）不进入运行投影
		r.seen[ev.ID] = struct{}{}
		return nil
	}
	runID, ok := runIDFromStream(ev.StreamID)
	if !ok {
		return fmt.Errorf("投影接收到非法的运行事件流：%s", ev.StreamID)
	}
	occurred, err := occurredAt(ev)
	if err != nil {
		return err
	}
	switch ev.Type {
	case domain.EventRunCreated, domain.EventStepApproved, domain.EventStepRejected, domain.EventStepCompleted, domain.EventRunStopped:
	case domain.EventStepExecuting, domain.EventStepOutput:
		// 执行开始与输出分块：仅进入时间线，供控制台实时展示
	case domain.EventToolboxInventoried, domain.EventToolboxProvisioning, domain.EventToolboxProvisioned, domain.EventToolboxCleaned:
		// 工具链台账事件：仅进入时间线
	case domain.EventPlannerFailed:
		// 规划失败事件：仅进入时间线
	case domain.EventStepProposed:
		var payload domain.StepProposed
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		if runID != payload.RunID {
			return fmt.Errorf("步骤事件运行标识与事件流不一致")
		}
		if r.metas[runID] == nil {
			r.metas[runID] = make(map[string]stepMeta)
		}
		r.metas[runID][payload.StepID] = stepMeta{action: payload.Action, target: payload.Target, rationale: payload.Rationale}
	case domain.EventTelemetryImported:
		var payload domain.TelemetryImported
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		if payload.StepID == "" {
			if r.background[runID] == nil {
				r.background[runID] = make(map[string]struct{})
			}
			r.background[runID][payload.AlertID] = struct{}{}
		}
	case domain.EventTelemetryCorrelated:
		var payload domain.TelemetryCorrelated
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			return fmt.Errorf("解析事件 %s 载荷失败：%w", ev.Type, err)
		}
		if runID != payload.RunID {
			return fmt.Errorf("关联事件运行标识与事件流不一致")
		}
		if r.classifications[runID] == nil {
			r.classifications[runID] = make(map[string]string)
		}
		r.classifications[runID][payload.StepID] = payload.Classification
		if r.findings[runID] == nil {
			r.findings[runID] = make(map[string]Finding)
		}
		if payload.Classification == domain.ClassificationDetected {
			delete(r.findings[runID], payload.StepID)
		} else {
			meta := r.metas[runID][payload.StepID]
			alertIDs := append([]string(nil), payload.AlertIDs...)
			if alertIDs == nil {
				alertIDs = []string{}
			}
			sort.Strings(alertIDs)
			note := "未检测到关联警报（检测缺口）"
			if payload.Classification == domain.ClassificationNoisy {
				note = "命中多条关联警报（告警噪声）"
			}
			r.findings[runID][payload.StepID] = Finding{
				RunID:          runID,
				StepID:         payload.StepID,
				Action:         meta.action,
				Target:         meta.target,
				Rationale:      meta.rationale,
				Classification: payload.Classification,
				AlertIDs:       alertIDs,
				Window: domain.Window{
					Start: payload.Window.Start.UTC(),
					End:   payload.Window.End.UTC(),
				},
				CorrelatedAt: payload.CorrelatedAt.UTC(),
				NoteZh:       note,
			}
		}
	default:
		return fmt.Errorf("未知事件类型：%s", ev.Type)
	}
	payloadCopy := make(json.RawMessage, len(ev.Payload))
	copy(payloadCopy, ev.Payload)
	r.timelines[runID] = append(r.timelines[runID], TimelineEvent{
		ID:         ev.ID,
		RunID:      runID,
		Version:    ev.Version,
		Type:       ev.Type,
		OccurredAt: occurred,
		Payload:    payloadCopy,
	})
	r.seen[ev.ID] = struct{}{}
	return nil
}

func (r *Registry) Timeline(runID string) TimelineView {
	r.mu.RLock()
	defer r.mu.RUnlock()
	view := TimelineView{RunID: runID, Events: []TimelineEvent{}}
	appendRun := func(id string) {
		for _, ev := range r.timelines[id] {
			copied := ev
			payload := make(json.RawMessage, len(ev.Payload))
			copy(payload, ev.Payload)
			copied.Payload = payload
			view.Events = append(view.Events, copied)
		}
	}
	if runID != "" {
		appendRun(runID)
		return view
	}
	ids := make([]string, 0, len(r.timelines))
	for id := range r.timelines {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		appendRun(id)
	}
	return view
}

func (r *Registry) Findings(runID string) FindingsView {
	r.mu.RLock()
	defer r.mu.RUnlock()
	view := FindingsView{RunID: runID, Findings: []Finding{}}
	collect := func(id string) {
		for _, finding := range r.findings[id] {
			copied := finding
			copied.AlertIDs = append([]string(nil), finding.AlertIDs...)
			if copied.AlertIDs == nil {
				copied.AlertIDs = []string{}
			}
			view.Findings = append(view.Findings, copied)
		}
	}
	if runID != "" {
		collect(runID)
	} else {
		ids := make([]string, 0, len(r.findings))
		for id := range r.findings {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			collect(id)
		}
	}
	sort.Slice(view.Findings, func(i, j int) bool {
		if view.Findings[i].RunID != view.Findings[j].RunID {
			return view.Findings[i].RunID < view.Findings[j].RunID
		}
		return view.Findings[i].StepID < view.Findings[j].StepID
	})
	return view
}

func (r *Registry) runCounts(id string) (detected, missed, noisy int) {
	for _, classification := range r.classifications[id] {
		switch classification {
		case domain.ClassificationDetected:
			detected++
		case domain.ClassificationMissed:
			missed++
		case domain.ClassificationNoisy:
			noisy++
		}
	}
	return detected, missed, noisy
}

func (r *Registry) Coverage(runID string) CoverageView {
	r.mu.RLock()
	defer r.mu.RUnlock()
	view := CoverageView{Runs: []RunCoverage{}}
	ids := make([]string, 0)
	if runID != "" {
		ids = append(ids, runID)
	} else {
		seen := make(map[string]struct{})
		for id := range r.classifications {
			seen[id] = struct{}{}
		}
		for id := range r.background {
			seen[id] = struct{}{}
		}
		for id := range seen {
			ids = append(ids, id)
		}
		sort.Strings(ids)
	}
	for _, id := range ids {
		detected, missed, noisy := r.runCounts(id)
		row := RunCoverage{
			RunID:            id,
			Detected:         detected,
			Missed:           missed,
			Noisy:            noisy,
			Total:            detected + missed + noisy,
			BackgroundAlerts: len(r.background[id]),
		}
		view.Runs = append(view.Runs, row)
		view.Overall.Detected += detected
		view.Overall.Missed += missed
		view.Overall.Noisy += noisy
		view.Overall.Total += row.Total
		view.Overall.BackgroundAlerts += row.BackgroundAlerts
	}
	return view
}
