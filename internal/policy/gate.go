package policy

import (
	"context"
	"time"

	"nezha_cyber_offsec/internal/domain"
)

type Gate struct {
	Now        func() time.Time
	RateWindow time.Duration
}

func NewGate(now func() time.Time) *Gate {
	if now == nil {
		now = time.Now
	}
	return &Gate{Now: now, RateWindow: time.Minute}
}

type Input struct {
	Scope         domain.ScopeSnapshot
	Action        string
	Target        string
	ApprovedCount int
	ApprovalTimes []time.Time
}

type Decision struct {
	Approved   bool
	ReasonCode string
	ReasonZh   string
	Terminate  bool
	StopReason string
	Summary    domain.GateSummary
	CheckedAt  time.Time
}

func WithinWindow(window domain.Window, now time.Time) bool {
	current := now.UTC()
	start := window.Start.UTC()
	end := window.End.UTC()
	return !current.Before(start) && current.Before(end)
}

func reject(code, reasonZh string, now time.Time) Decision {
	return Decision{Approved: false, ReasonCode: code, ReasonZh: reasonZh, CheckedAt: now}
}

func (g *Gate) Evaluate(ctx context.Context, in Input) Decision {
	now := g.Now().UTC()
	if ctx != nil && ctx.Err() != nil {
		decision := reject(domain.ReasonKillSwitch, "Kill switch 已触发，拒绝执行步骤并终止运行", now)
		decision.Terminate = true
		decision.StopReason = domain.StopReasonKillSwitch
		return decision
	}
	if !in.Scope.OwnershipVerified {
		return reject(domain.ReasonOwnershipUnverified, "未完成目标所有权验证，拒绝执行步骤", now)
	}
	matched, err := MatchAllowlist(in.Scope.Allowlist, in.Target)
	if err != nil {
		return reject(domain.ReasonInvalidTarget, "目标格式无效，拒绝执行步骤", now)
	}
	if !matched {
		return reject(domain.ReasonTargetNotAllowed, "目标不在授权允许列表内，拒绝执行步骤", now)
	}
	if !WithinWindow(in.Scope.Window, now) {
		return reject(domain.ReasonOutsideTimeWindow, "当前 UTC 时间不在授权时间窗内，拒绝执行步骤", now)
	}
	if in.Scope.MaxSteps <= 0 || in.ApprovedCount >= in.Scope.MaxSteps {
		decision := reject(domain.ReasonQuotaExhausted, "已达到单次运行最大批准步骤额度，终止运行", now)
		decision.Terminate = true
		decision.StopReason = domain.StopReasonBudgetExhausted
		return decision
	}
	rateWindow := g.RateWindow
	if rateWindow <= 0 {
		rateWindow = time.Minute
	}
	cutoff := now.Add(-rateWindow)
	recent := 0
	for _, approvedAt := range in.ApprovalTimes {
		t := approvedAt.UTC()
		if t.After(cutoff) && !t.After(now) {
			recent++
		}
	}
	limit := in.Scope.MaxStepsPerMinute
	if limit <= 0 || recent >= limit {
		return reject(domain.ReasonRateLimited, "已达到每分钟批准步骤速率上限，拒绝执行步骤", now)
	}
	return Decision{
		Approved:  true,
		CheckedAt: now,
		Summary: domain.GateSummary{
			Result:              "approved",
			ApprovedCount:       in.ApprovedCount + 1,
			MaxSteps:            in.Scope.MaxSteps,
			ApprovalsLastMinute: recent + 1,
			MaxStepsPerMinute:   limit,
			CheckedAt:           now,
		},
	}
}
