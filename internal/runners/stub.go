package runners

import (
	"context"
	"errors"
	"time"
)

type StubExecutor struct {
	Secret []byte
	Now    func() time.Time
}

func NewStubExecutor(secret []byte, now func() time.Time) *StubExecutor {
	if now == nil {
		now = time.Now
	}
	copied := make([]byte, len(secret))
	copy(copied, secret)
	return &StubExecutor{Secret: copied, Now: now}
}

func stubElapsedMS(action string) int64 {
	switch action {
	case "http_baseline":
		return 12
	case "dns_baseline":
		return 4
	case "tls_baseline":
		return 7
	default:
		return 0
	}
}

func (s *StubExecutor) Execute(ctx context.Context, step ApprovedStep) (Receipt, error) {
	if ctx != nil && ctx.Err() != nil {
		return Receipt{}, ctx.Err()
	}
	if step.RunID == "" || step.StepID == "" {
		return Receipt{}, errors.New("桩执行器缺少运行或步骤标识")
	}
	if len(s.Secret) == 0 {
		return Receipt{}, errors.New("桩执行器缺少 HMAC 密钥")
	}
	method := step.Method
	path := step.Path
	if method == "" || path == "" {
		derivedMethod, derivedPath, _, ok := DeriveRequest(step.Action, step.Target)
		if !ok {
			return Receipt{}, errors.New("不支持的步骤类型")
		}
		method = derivedMethod
		path = derivedPath
	}
	headers := BuildHeaders(s.Secret, step.RunID, step.StepID, s.Now().UTC(), method, path, step.Body)
	if !VerifyHeaders(s.Secret, headers, step.RunID, step.StepID, method, path, step.Body) {
		return Receipt{}, errors.New("归因签名自检失败")
	}
	elapsed := stubElapsedMS(step.Action)
	if elapsed == 0 {
		return Receipt{}, errors.New("不支持的步骤类型")
	}
	return Receipt{Status: "ok", ElapsedMS: elapsed, Simulated: true}, nil
}
