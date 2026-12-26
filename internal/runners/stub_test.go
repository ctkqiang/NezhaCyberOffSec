package runners

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

var stubFixedNow = time.Date(2026, 6, 1, 9, 30, 0, 123456789, time.UTC)

func fixedStub(secret []byte) *StubExecutor {
	return NewStubExecutor(secret, func() time.Time { return stubFixedNow })
}

func TestStubExecutorDeterministicReceiptsTable(t *testing.T) {
	cases := []struct {
		name        string
		action      string
		target      string
		method      string
		path        string
		body        []byte
		wantElapsed int64
	}{
		{name: "HTTP基线固定耗时", action: "http_baseline", target: "example.com", wantElapsed: 12},
		{name: "DNS基线固定耗时", action: "dns_baseline", target: "api.example.com", wantElapsed: 4},
		{name: "TLS基线固定耗时", action: "tls_baseline", target: "tls.example.com", wantElapsed: 7},
		{name: "显式请求方法与路径", action: "http_baseline", target: "example.com", method: "HEAD", path: "/health", body: []byte("abc"), wantElapsed: 12},
		{name: "仅显式方法时推导路径", action: "dns_baseline", target: "example.com", method: "DNS", wantElapsed: 4},
		{name: "仅显式路径时推导方法", action: "tls_baseline", target: "example.com", path: "example.com", wantElapsed: 7},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exec := fixedStub([]byte("secret-one"))
			step := ApprovedStep{RunID: "run-1", StepID: "step-1", Action: tc.action, Target: tc.target, Method: tc.method, Path: tc.path, Body: tc.body}
			first, err := exec.Execute(context.Background(), step)
			if err != nil {
				t.Fatalf("执行失败：%v", err)
			}
			second, err := exec.Execute(context.Background(), step)
			if err != nil {
				t.Fatalf("再次执行失败：%v", err)
			}
			if first.Status != "ok" || !first.Simulated || first.ElapsedMS != tc.wantElapsed {
				t.Fatalf("回执错误：%+v", first)
			}
			if first != second {
				t.Fatalf("桩回执应确定性一致：%+v != %+v", first, second)
			}
		})
	}
}

func TestStubExecutorValidationTable(t *testing.T) {
	cases := []struct {
		name        string
		secret      []byte
		step        ApprovedStep
		ctx         func() context.Context
		errContains string
		wantErr     error
	}{
		{name: "缺少运行标识", secret: []byte("s"), step: ApprovedStep{StepID: "step-1", Action: "http_baseline", Target: "example.com"}, errContains: "缺少运行或步骤标识"},
		{name: "缺少步骤标识", secret: []byte("s"), step: ApprovedStep{RunID: "run-1", Action: "http_baseline", Target: "example.com"}, errContains: "缺少运行或步骤标识"},
		{name: "缺少HMAC密钥", secret: nil, step: ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "http_baseline", Target: "example.com"}, errContains: "缺少 HMAC 密钥"},
		{name: "空HMAC密钥切片", secret: []byte{}, step: ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "http_baseline", Target: "example.com"}, errContains: "缺少 HMAC 密钥"},
		{name: "未知动作走推导", secret: []byte("s"), step: ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "shell", Target: "example.com"}, errContains: "不支持的步骤类型"},
		{name: "未知动作带显式请求", secret: []byte("s"), step: ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "shell", Target: "example.com", Method: "GET", Path: "/"}, errContains: "不支持的步骤类型"},
		{name: "空动作", secret: []byte("s"), step: ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "", Target: "example.com"}, errContains: "不支持的步骤类型"},
		{
			name:        "上下文已取消",
			secret:      []byte("s"),
			step:        ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "http_baseline", Target: "example.com"},
			ctx:         func() context.Context { ctx, cancel := context.WithCancel(context.Background()); cancel(); return ctx },
			errContains: "context canceled",
			wantErr:     context.Canceled,
		},
		{
			name:   "上下文已超时",
			secret: []byte("s"),
			step:   ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "http_baseline", Target: "example.com"},
			ctx: func() context.Context {
				ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
				cancel()
				return ctx
			},
			errContains: "deadline exceeded",
			wantErr:     context.DeadlineExceeded,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.ctx != nil {
				ctx = tc.ctx()
			}
			exec := fixedStub(tc.secret)
			receipt, err := exec.Execute(ctx, tc.step)
			if err == nil {
				t.Fatalf("期望错误包含 %q，实际成功返回 %+v", tc.errContains, receipt)
			}
			if !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("错误信息应包含 %q，实际 %q", tc.errContains, err.Error())
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("错误应匹配 %v，实际 %v", tc.wantErr, err)
			}
			if receipt != (Receipt{}) {
				t.Fatalf("失败时不应返回回执：%+v", receipt)
			}
		})
	}
}

func TestNewStubExecutorCopiesSecretAndDefaultsClock(t *testing.T) {
	secret := []byte("copied-secret")
	exec := NewStubExecutor(secret, nil)
	secret[0] = 'X'
	if string(exec.Secret) != "copied-secret" {
		t.Fatalf("执行器应复制密钥切片：%q", exec.Secret)
	}
	if exec.Now == nil {
		t.Fatal("未注入时钟时应使用默认时钟")
	}
	receipt, err := exec.Execute(context.Background(), ApprovedStep{RunID: "run-1", StepID: "step-1", Action: "http_baseline", Target: "example.com"})
	if err != nil || receipt.Status != "ok" || !receipt.Simulated || receipt.ElapsedMS != 12 {
		t.Fatalf("默认时钟下执行结果错误：%+v %v", receipt, err)
	}
}

func TestStubExecutorConcurrentCalls(t *testing.T) {
	exec := fixedStub([]byte("concurrent-secret"))
	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			actions := []string{"http_baseline", "dns_baseline", "tls_baseline"}
			action := actions[index%len(actions)]
			receipt, err := exec.Execute(context.Background(), ApprovedStep{
				RunID:  "run-1",
				StepID: "step-" + string(rune('a'+index%26)),
				Action: action,
				Target: "example.com",
			})
			if err != nil {
				errs <- err
				return
			}
			if receipt.Status != "ok" || !receipt.Simulated {
				errs <- errors.New("回执状态异常")
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("并发执行失败：%v", err)
	}
}
