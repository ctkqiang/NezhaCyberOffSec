package correlator

import (
	"sort"
	"time"

	"nezha_cyber_offsec/internal/domain"
)

type Result struct {
	Classification string
	AlertIDs       []string
	Window         domain.Window
}

func classifyAlerts(alerts []domain.TelemetryAlert, stepID string, completedAt time.Time, window time.Duration) (string, []string) {
	if window < 0 {
		window = 0
	}
	start := completedAt.UTC()
	end := start.Add(window)
	matched := make([]string, 0)
	for _, alert := range alerts {
		if alert.StepID == "" || alert.StepID != stepID {
			continue
		}
		observed := alert.ObservedAt.UTC()
		if observed.Before(start) || observed.After(end) {
			continue
		}
		matched = append(matched, alert.AlertID)
	}
	sort.Strings(matched)
	switch len(matched) {
	case 0:
		return domain.ClassificationMissed, matched
	case 1:
		return domain.ClassificationDetected, matched
	default:
		return domain.ClassificationNoisy, matched
	}
}

func Analyze(run *domain.Run, stepID string, window time.Duration) (Result, bool) {
	if run == nil {
		return Result{}, false
	}
	step, exists := run.Steps[stepID]
	if !exists || step.Status != domain.StepStatusCompleted || step.CompletedAt.IsZero() {
		return Result{}, false
	}
	if window < 0 {
		window = 0
	}
	alerts := make([]domain.TelemetryAlert, 0, len(run.Alerts))
	for _, alertID := range run.AlertOrder {
		alert, ok := run.Alerts[alertID]
		if !ok {
			continue
		}
		alerts = append(alerts, alert)
	}
	classification, alertIDs := classifyAlerts(alerts, stepID, step.CompletedAt, window)
	start := step.CompletedAt.UTC()
	return Result{
		Classification: classification,
		AlertIDs:       alertIDs,
		Window:         domain.Window{Start: start, End: start.Add(window)},
	}, true
}

func SameAsCurrent(current *domain.Correlation, result Result) bool {
	if current == nil {
		return false
	}
	if current.Classification != result.Classification {
		return false
	}
	if len(current.AlertIDs) != len(result.AlertIDs) {
		return false
	}
	currentIDs := append([]string(nil), current.AlertIDs...)
	sort.Strings(currentIDs)
	for i := range currentIDs {
		if currentIDs[i] != result.AlertIDs[i] {
			return false
		}
	}
	return current.Window.Start.Equal(result.Window.Start) && current.Window.End.Equal(result.Window.End)
}
