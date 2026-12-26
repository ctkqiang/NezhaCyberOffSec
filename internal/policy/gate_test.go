package policy

import (
	"context"
	"strings"
	"testing"
	"time"

	"nezha_cyber_offsec/internal/domain"
)

var gateNow = time.Date(2026, 3, 15, 12, 0, 0, 0, time.UTC)

func baseScope() domain.ScopeSnapshot {
	return domain.ScopeSnapshot{
		EngagementID: "eng-2026-001",
		Allowlist:    []string{"example.com", "*.example.org", "10.0.0.0/8", "2001:db8::/32"},
		Window: domain.Window{
			Start: gateNow.Add(-time.Hour),
			End:   gateNow.Add(time.Hour),
		},
		OwnershipVerified: true,
		MaxSteps:          5,
		MaxStepsPerMinute: 3,
		VerifiedAt:        gateNow.Add(-2 * time.Hour),
	}
}

func fixedGate() *Gate {
	return NewGate(func() time.Time { return gateNow })
}

func TestGateEvaluateTable(t *testing.T) {
	cases := []struct {
		name            string
		mutateScope     func(scope *domain.ScopeSnapshot)
		ctx             func() context.Context
		action          string
		target          string
		approvedCount   int
		approvalTimes   []time.Time
		wantApproved    bool
		wantReason      string
		wantTerminate   bool
		wantStopReason  string
		wantApprovedCnt int
		wantRecent      int
	}{
		{
			name:            "精确域名通过",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:            "精确域名大小写与尾点归一化通过",
			action:          domain.ActionDNSBaseline,
			target:          "EXAMPLE.COM.",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:            "通配子域通过",
			action:          domain.ActionTLSBaseline,
			target:          "api.example.org",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:            "多级通配子域通过",
			action:          domain.ActionHTTPBaseline,
			target:          "v2.api.example.org",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:       "通配不匹配根域",
			action:     domain.ActionHTTPBaseline,
			target:     "example.org",
			wantReason: domain.ReasonTargetNotAllowed,
		},
		{
			name:       "精确域名不匹配子域",
			action:     domain.ActionHTTPBaseline,
			target:     "sub.example.com",
			wantReason: domain.ReasonTargetNotAllowed,
		},
		{
			name:       "通配后缀伪装被拒绝",
			action:     domain.ActionHTTPBaseline,
			target:     "notexample.org",
			wantReason: domain.ReasonTargetNotAllowed,
		},
		{
			name:       "CIDR范围外IP被拒绝",
			action:     domain.ActionTLSBaseline,
			target:     "11.1.2.3",
			wantReason: domain.ReasonTargetNotAllowed,
		},
		{
			name:            "CIDRv4范围内IP通过",
			action:          domain.ActionTLSBaseline,
			target:          "10.20.30.40",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:            "CIDRv6范围内IP通过",
			action:          domain.ActionTLSBaseline,
			target:          "2001:db8::1",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:       "含协议目标格式无效",
			action:     domain.ActionHTTPBaseline,
			target:     "http://example.com",
			wantReason: domain.ReasonInvalidTarget,
		},
		{
			name:       "含路径目标格式无效",
			action:     domain.ActionHTTPBaseline,
			target:     "example.com/path",
			wantReason: domain.ReasonInvalidTarget,
		},
		{
			name:       "含端口目标格式无效",
			action:     domain.ActionHTTPBaseline,
			target:     "example.com:443",
			wantReason: domain.ReasonInvalidTarget,
		},
		{
			name:       "含空白目标格式无效",
			action:     domain.ActionHTTPBaseline,
			target:     "example.com evil.com",
			wantReason: domain.ReasonInvalidTarget,
		},
		{
			name:       "空目标格式无效",
			action:     domain.ActionHTTPBaseline,
			target:     "",
			wantReason: domain.ReasonInvalidTarget,
		},
		{
			name:       "字符串化IP绕过失败",
			action:     domain.ActionHTTPBaseline,
			target:     "10.0.0.1.evil.com",
			wantReason: domain.ReasonTargetNotAllowed,
		},
		{
			name:            "IPv4映射IPv6归一化后命中IPv4网段",
			action:          domain.ActionTLSBaseline,
			target:          "::ffff:10.0.0.1",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:       "CIDRv6范围外IP被拒绝",
			action:     domain.ActionTLSBaseline,
			target:     "2001:db9::1",
			wantReason: domain.ReasonTargetNotAllowed,
		},
		{
			name:        "未完成所有权验证直接拒绝",
			mutateScope: func(scope *domain.ScopeSnapshot) { scope.OwnershipVerified = false },
			action:      domain.ActionHTTPBaseline,
			target:      "not-in-allowlist.example.net",
			wantReason:  domain.ReasonOwnershipUnverified,
		},
		{
			name: "时间窗尚未开始被拒绝",
			mutateScope: func(scope *domain.ScopeSnapshot) {
				scope.Window = domain.Window{Start: gateNow.Add(time.Second), End: gateNow.Add(time.Hour)}
			},
			action:     domain.ActionHTTPBaseline,
			target:     "example.com",
			wantReason: domain.ReasonOutsideTimeWindow,
		},
		{
			name: "时间窗结束瞬间被拒绝",
			mutateScope: func(scope *domain.ScopeSnapshot) {
				scope.Window = domain.Window{Start: gateNow.Add(-time.Hour), End: gateNow}
			},
			action:     domain.ActionHTTPBaseline,
			target:     "example.com",
			wantReason: domain.ReasonOutsideTimeWindow,
		},
		{
			name: "时间窗开始瞬间通过",
			mutateScope: func(scope *domain.ScopeSnapshot) {
				scope.Window = domain.Window{Start: gateNow, End: gateNow.Add(time.Hour)}
			},
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name: "时间窗已过期被拒绝",
			mutateScope: func(scope *domain.ScopeSnapshot) {
				scope.Window = domain.Window{Start: gateNow.Add(-3 * time.Hour), End: gateNow.Add(-time.Hour)}
			},
			action:     domain.ActionHTTPBaseline,
			target:     "example.com",
			wantReason: domain.ReasonOutsideTimeWindow,
		},
		{
			name:           "总额度耗尽终止运行",
			action:         domain.ActionHTTPBaseline,
			target:         "example.com",
			approvedCount:  5,
			wantReason:     domain.ReasonQuotaExhausted,
			wantTerminate:  true,
			wantStopReason: domain.StopReasonBudgetExhausted,
		},
		{
			name: "零额度视为耗尽",
			mutateScope: func(scope *domain.ScopeSnapshot) {
				scope.MaxSteps = 0
			},
			action:         domain.ActionHTTPBaseline,
			target:         "example.com",
			wantReason:     domain.ReasonQuotaExhausted,
			wantTerminate:  true,
			wantStopReason: domain.StopReasonBudgetExhausted,
		},
		{
			name:            "总额度剩余一步通过",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			approvedCount:   4,
			wantApproved:    true,
			wantApprovedCnt: 5,
			wantRecent:      1,
		},
		{
			name:          "每分钟速率达到上限拒绝步骤但不终止",
			action:        domain.ActionHTTPBaseline,
			target:        "example.com",
			approvalTimes: []time.Time{gateNow.Add(-50 * time.Second), gateNow.Add(-20 * time.Second), gateNow.Add(-5 * time.Second)},
			wantReason:    domain.ReasonRateLimited,
		},
		{
			name:            "一分钟之前的批准不计入速率",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			approvalTimes:   []time.Time{gateNow.Add(-time.Minute), gateNow.Add(-2 * time.Minute)},
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:            "未来时间批准不计入速率",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			approvalTimes:   []time.Time{gateNow.Add(time.Second), gateNow.Add(time.Minute)},
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      1,
		},
		{
			name:            "非UTC时区的批准时间正确计入",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			approvalTimes:   []time.Time{gateNow.Add(-10 * time.Second).In(time.FixedZone("东八区", 8*3600))},
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      2,
		},
		{
			name:            "达到速率上限前一分钟边界外通过",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			approvalTimes:   []time.Time{gateNow.Add(-time.Minute - time.Nanosecond), gateNow.Add(-time.Second)},
			wantApproved:    true,
			wantApprovedCnt: 1,
			wantRecent:      2,
		},
		{
			name: "每分钟速率上限为零默认拒绝",
			mutateScope: func(scope *domain.ScopeSnapshot) {
				scope.MaxStepsPerMinute = 0
			},
			action:     domain.ActionHTTPBaseline,
			target:     "example.com",
			wantReason: domain.ReasonRateLimited,
		},
		{
			name:           "Kill switch上下文取消优先拒绝并终止",
			ctx:            func() context.Context { ctx, cancel := context.WithCancel(context.Background()); cancel(); return ctx },
			mutateScope:    func(scope *domain.ScopeSnapshot) { scope.OwnershipVerified = false },
			action:         domain.ActionHTTPBaseline,
			target:         "outside.example.net",
			wantReason:     domain.ReasonKillSwitch,
			wantTerminate:  true,
			wantStopReason: domain.StopReasonKillSwitch,
		},
		{
			name:            "上限为三时第二次批准通过",
			action:          domain.ActionHTTPBaseline,
			target:          "example.com",
			approvedCount:   1,
			approvalTimes:   []time.Time{gateNow.Add(-30 * time.Second)},
			wantApproved:    true,
			wantApprovedCnt: 2,
			wantRecent:      2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			scope := baseScope()
			if tc.mutateScope != nil {
				tc.mutateScope(&scope)
			}
			ctx := context.Background()
			if tc.ctx != nil {
				ctx = tc.ctx()
			}
			decision := fixedGate().Evaluate(ctx, Input{
				Scope:         scope,
				Action:        tc.action,
				Target:        tc.target,
				ApprovedCount: tc.approvedCount,
				ApprovalTimes: tc.approvalTimes,
			})
			if decision.Approved != tc.wantApproved {
				t.Fatalf("Approved 期望 %v，实际 %v（原因 %s：%s）", tc.wantApproved, decision.Approved, decision.ReasonCode, decision.ReasonZh)
			}
			if !decision.CheckedAt.Equal(gateNow) {
				t.Fatalf("CheckedAt 应为固定时钟 %v，实际 %v", gateNow, decision.CheckedAt)
			}
			if decision.Terminate != tc.wantTerminate {
				t.Fatalf("Terminate 期望 %v，实际 %v", tc.wantTerminate, decision.Terminate)
			}
			if decision.StopReason != tc.wantStopReason {
				t.Fatalf("StopReason 期望 %q，实际 %q", tc.wantStopReason, decision.StopReason)
			}
			if tc.wantApproved {
				if decision.ReasonCode != "" || decision.ReasonZh != "" {
					t.Fatalf("批准时不应包含拒绝原因：%q %q", decision.ReasonCode, decision.ReasonZh)
				}
				if decision.Summary.Result != "approved" {
					t.Fatalf("Summary.Result 应为 approved，实际 %q", decision.Summary.Result)
				}
				if decision.Summary.ApprovedCount != tc.wantApprovedCnt {
					t.Fatalf("Summary.ApprovedCount 期望 %d，实际 %d", tc.wantApprovedCnt, decision.Summary.ApprovedCount)
				}
				if decision.Summary.MaxSteps != scope.MaxSteps {
					t.Fatalf("Summary.MaxSteps 期望 %d，实际 %d", scope.MaxSteps, decision.Summary.MaxSteps)
				}
				if decision.Summary.ApprovalsLastMinute != tc.wantRecent {
					t.Fatalf("Summary.ApprovalsLastMinute 期望 %d，实际 %d", tc.wantRecent, decision.Summary.ApprovalsLastMinute)
				}
				if decision.Summary.MaxStepsPerMinute != scope.MaxStepsPerMinute {
					t.Fatalf("Summary.MaxStepsPerMinute 期望 %d，实际 %d", scope.MaxStepsPerMinute, decision.Summary.MaxStepsPerMinute)
				}
				if !decision.Summary.CheckedAt.Equal(gateNow) {
					t.Fatalf("Summary.CheckedAt 应为固定时钟，实际 %v", decision.Summary.CheckedAt)
				}
			} else {
				if decision.ReasonCode != tc.wantReason {
					t.Fatalf("ReasonCode 期望 %q，实际 %q", tc.wantReason, decision.ReasonCode)
				}
				if decision.ReasonZh == "" {
					t.Fatal("拒绝判定必须提供中文原因")
				}
				if !containsChinese(decision.ReasonZh) {
					t.Fatalf("拒绝原因应包含中文：%q", decision.ReasonZh)
				}
				if decision.Summary.Result != "" {
					t.Fatalf("拒绝时不应填写批准摘要：%+v", decision.Summary)
				}
			}
		})
	}
}

func containsChinese(value string) bool {
	for _, r := range value {
		if r >= 0x4E00 && r <= 0x9FFF {
			return true
		}
	}
	return false
}

func TestWithinWindowTable(t *testing.T) {
	start := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(2 * time.Hour)
	window := domain.Window{Start: start, End: end}
	cases := []struct {
		name string
		now  time.Time
		want bool
	}{
		{name: "早于开始", now: start.Add(-time.Nanosecond), want: false},
		{name: "等于开始", now: start, want: true},
		{name: "区间中部", now: start.Add(time.Hour), want: true},
		{name: "结束前一纳秒", now: end.Add(-time.Nanosecond), want: true},
		{name: "等于结束", now: end, want: false},
		{name: "晚于结束", now: end.Add(time.Nanosecond), want: false},
		{name: "非UTC时区等价时刻", now: start.In(time.FixedZone("西五区", -5*3600)), want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := WithinWindow(window, tc.now); got != tc.want {
				t.Fatalf("WithinWindow 期望 %v，实际 %v", tc.want, got)
			}
		})
	}
}

func TestGateCustomRateWindow(t *testing.T) {
	gate := NewGate(func() time.Time { return gateNow })
	gate.RateWindow = 30 * time.Second
	scope := baseScope()
	scope.MaxStepsPerMinute = 1
	decision := gate.Evaluate(context.Background(), Input{
		Scope:         scope,
		Action:        domain.ActionHTTPBaseline,
		Target:        "example.com",
		ApprovalTimes: []time.Time{gateNow.Add(-45 * time.Second)},
	})
	if !decision.Approved {
		t.Fatalf("30 秒窗口外批准不应计数，实际被拒：%s", decision.ReasonCode)
	}
	decision = gate.Evaluate(context.Background(), Input{
		Scope:         scope,
		Action:        domain.ActionHTTPBaseline,
		Target:        "example.com",
		ApprovalTimes: []time.Time{gateNow.Add(-10 * time.Second)},
	})
	if decision.Approved || decision.ReasonCode != domain.ReasonRateLimited {
		t.Fatalf("30 秒窗口内批准应触发速率限制：%+v", decision)
	}
}

func TestGateDefaultNowAndMissingOwnershipPriority(t *testing.T) {
	gate := NewGate(nil)
	scope := baseScope()
	scope.Window = domain.Window{Start: time.Now().UTC().Add(-time.Hour), End: time.Now().UTC().Add(time.Hour)}
	scope.OwnershipVerified = false
	decision := gate.Evaluate(context.Background(), Input{Scope: scope, Action: domain.ActionHTTPBaseline, Target: "example.com"})
	if decision.Approved || decision.ReasonCode != domain.ReasonOwnershipUnverified {
		t.Fatalf("应首先因未验证所有权拒绝：%+v", decision)
	}
	if len(decision.ReasonZh) == 0 || !strings.Contains(decision.ReasonZh, "所有权") {
		t.Fatalf("中文原因应与所有权相关：%q", decision.ReasonZh)
	}
}
